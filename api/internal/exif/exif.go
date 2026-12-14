package exif

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math"
	"os"
	"strings"
	"time"
)

// GPSData holds extracted location coordinates.
type GPSData struct {
	Lat      float64
	Lng      float64
	Alt      float64
	Accuracy float64
}

// PhotoMeta holds EXIF metadata and dimensions extracted from an image file.
type PhotoMeta struct {
	GPS         *GPSData
	Make        string
	Model       string
	TakenAt     *time.Time
	Width       int
	Height      int
	Orientation int // EXIF Orientation 1..8 (0 or 1 = normal)
}

// ExtractDimensions reads image width and height without decoding all pixels.
func ExtractDimensions(path string) (int, int, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0, err
	}
	defer f.Close()
	cfg, _, err := image.DecodeConfig(f)
	if err != nil {
		return 0, 0, err
	}
	return cfg.Width, cfg.Height, nil
}

// ExtractMetadata extracts dimensions and (for JPEGs) EXIF GPS, camera make/model, and capture timestamp.
func ExtractMetadata(path string) (*PhotoMeta, error) {
	meta := &PhotoMeta{}
	if w, h, err := ExtractDimensions(path); err == nil {
		meta.Width = w
		meta.Height = h
	}

	f, err := os.Open(path)
	if err != nil {
		return meta, err
	}
	defer f.Close()

	tiffData, err := readJPEGExif(f)
	if err != nil {
		// Non-JPEG or no EXIF segment; return dimensions if we got them.
		return meta, nil
	}

	if err := parseTIFFMetadata(tiffData, meta); err != nil {
		return meta, nil
	}
	// Orientations 5..8 swap width and height.
	if meta.Orientation >= 5 && meta.Orientation <= 8 && meta.Width > 0 && meta.Height > 0 {
		meta.Width, meta.Height = meta.Height, meta.Width
	}
	return meta, nil
}

// ExtractGPS parses a JPEG file's APP1 EXIF segment for GPS coordinates.
func ExtractGPS(path string) (*GPSData, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	data, err := readJPEGExif(f)
	if err != nil {
		return nil, err
	}
	return parseGPSFromEXIF(data)
}

// readJPEGExif scans JPEG segments for the APP1 "Exif\x00\x00" payload and returns the TIFF bytes.
func readJPEGExif(r *os.File) ([]byte, error) {
	soi := make([]byte, 2)
	if _, err := io.ReadFull(r, soi); err != nil || !bytes.Equal(soi, []byte{0xFF, 0xD8}) {
		return nil, fmt.Errorf("not a JPEG: magic bytes")
	}

	b := make([]byte, 1)
	lenBuf := make([]byte, 2)

	for {
		for {
			if _, err := io.ReadFull(r, b); err != nil {
				return nil, fmt.Errorf("read marker prefix: %w", err)
			}
			if b[0] == 0xFF {
				break
			}
		}

		var marker byte
		for {
			if _, err := io.ReadFull(r, b); err != nil {
				return nil, fmt.Errorf("read marker byte: %w", err)
			}
			if b[0] != 0xFF {
				marker = b[0]
				break
			}
		}

		if marker == 0xD9 || marker == 0xDA {
			break
		}
		if marker == 0x00 || marker == 0x01 || (marker >= 0xD0 && marker <= 0xD8) {
			continue
		}

		if _, err := io.ReadFull(r, lenBuf); err != nil {
			return nil, fmt.Errorf("read segment length: %w", err)
		}
		length := int(binary.BigEndian.Uint16(lenBuf))
		if length < 2 {
			return nil, fmt.Errorf("invalid segment length %d for marker %02x", length, marker)
		}
		payloadLen := length - 2

		if marker == 0xE1 {
			app1Data := make([]byte, payloadLen)
			if _, err := io.ReadFull(r, app1Data); err != nil {
				return nil, fmt.Errorf("read APP1: %w", err)
			}
			if len(app1Data) >= 6 && bytes.Equal(app1Data[:6], []byte("Exif\x00\x00")) {
				return app1Data[6:], nil
			}
			continue
		}

		if _, err := r.Seek(int64(payloadLen), io.SeekCurrent); err != nil {
			return nil, fmt.Errorf("skip segment %02x: %w", marker, err)
		}
	}

	return nil, fmt.Errorf("no EXIF data found in JPEG")
}

func tiffOrder(tiffData []byte) (binary.ByteOrder, error) {
	if len(tiffData) < 8 {
		return nil, fmt.Errorf("exif data too short")
	}
	var order binary.ByteOrder
	switch {
	case bytes.Equal(tiffData[:2], []byte{0x49, 0x49}):
		order = binary.LittleEndian
	case bytes.Equal(tiffData[:2], []byte{0x4D, 0x4D}):
		order = binary.BigEndian
	default:
		return nil, fmt.Errorf("invalid TIFF header")
	}
	if magic := order.Uint16(tiffData[2:4]); magic != 0x002A {
		return nil, fmt.Errorf("invalid TIFF magic: %04x", magic)
	}
	return order, nil
}

func parseTIFFMetadata(tiffData []byte, meta *PhotoMeta) error {
	order, err := tiffOrder(tiffData)
	if err != nil {
		return err
	}

	ifdOffset := int(order.Uint32(tiffData[4:8]))
	if ifdOffset < 8 || ifdOffset+2 > len(tiffData) {
		return fmt.Errorf("invalid IFD offset %d", ifdOffset)
	}

	numEntries := int(order.Uint16(tiffData[ifdOffset : ifdOffset+2]))
	var gpsIfdOffset, exifIfdOffset uint32

	for i := 0; i < numEntries; i++ {
		entryStart := ifdOffset + 2 + i*12
		if entryStart+12 > len(tiffData) {
			break
		}
		tag := order.Uint16(tiffData[entryStart : entryStart+2])
		fieldType := order.Uint16(tiffData[entryStart+2 : entryStart+4])
		count := order.Uint32(tiffData[entryStart+4 : entryStart+8])

		switch tag {
		case 0x010F: // Make
			meta.Make = readASCIIField(fieldType, count, tiffData, entryStart, order)
		case 0x0110: // Model
			meta.Model = readASCIIField(fieldType, count, tiffData, entryStart, order)
		case 0x0112: // Orientation (SHORT = 3)
			if fieldType == 3 && count >= 1 {
				meta.Orientation = int(order.Uint16(tiffData[entryStart+8 : entryStart+10]))
			}
		case 0x0132: // DateTime (fallback)
			if meta.TakenAt == nil {
				if t, ok := parseExifDate(readASCIIField(fieldType, count, tiffData, entryStart, order)); ok {
					meta.TakenAt = &t
				}
			}
		case 0x8769: // ExifIFDPointer
			exifIfdOffset = order.Uint32(tiffData[entryStart+8 : entryStart+12])
		case 0x8825: // GPSInfoIFDPointer
			gpsIfdOffset = order.Uint32(tiffData[entryStart+8 : entryStart+12])
		}
	}

	if exifIfdOffset >= 8 && int(exifIfdOffset)+2 <= len(tiffData) {
		exifPos := int(exifIfdOffset)
		exifEntries := int(order.Uint16(tiffData[exifPos : exifPos+2]))
		for i := 0; i < exifEntries; i++ {
			entryStart := exifPos + 2 + i*12
			if entryStart+12 > len(tiffData) {
				break
			}
			tag := order.Uint16(tiffData[entryStart : entryStart+2])
			fieldType := order.Uint16(tiffData[entryStart+2 : entryStart+4])
			count := order.Uint32(tiffData[entryStart+4 : entryStart+8])
			if tag == 0x9003 || tag == 0x9004 { // DateTimeOriginal / DateTimeDigitized
				if t, ok := parseExifDate(readASCIIField(fieldType, count, tiffData, entryStart, order)); ok {
					meta.TakenAt = &t
					if tag == 0x9003 {
						break
					}
				}
			}
		}
	}

	if gpsIfdOffset != 0 {
		if gps, err := parseGPSIFD(tiffData, int(gpsIfdOffset), order); err == nil {
			meta.GPS = gps
		}
	}
	return nil
}

func parseGPSFromEXIF(tiffData []byte) (*GPSData, error) {
	order, err := tiffOrder(tiffData)
	if err != nil {
		return nil, err
	}

	ifdOffset := int(order.Uint32(tiffData[4:8]))
	if ifdOffset < 8 || ifdOffset+2 > len(tiffData) {
		return nil, fmt.Errorf("invalid IFD offset %d", ifdOffset)
	}

	numEntries := int(order.Uint16(tiffData[ifdOffset : ifdOffset+2]))
	var gpsIfdOffset uint32

	for i := 0; i < numEntries; i++ {
		entryStart := ifdOffset + 2 + i*12
		if entryStart+12 > len(tiffData) {
			break
		}
		tag := order.Uint16(tiffData[entryStart : entryStart+2])
		if tag == 0x8825 {
			gpsIfdOffset = order.Uint32(tiffData[entryStart+8 : entryStart+12])
			break
		}
	}

	if gpsIfdOffset == 0 {
		return nil, fmt.Errorf("no GPS IFD pointer found")
	}
	return parseGPSIFD(tiffData, int(gpsIfdOffset), order)
}

func parseGPSIFD(tiffData []byte, gpsPos int, order binary.ByteOrder) (*GPSData, error) {
	if gpsPos < 8 || gpsPos+2 > len(tiffData) {
		return nil, fmt.Errorf("GPS IFD out of bounds")
	}

	gpsNumEntries := int(order.Uint16(tiffData[gpsPos : gpsPos+2]))

	var (
		latRatios, lngRatios [3]float64
		latRef, lngRef       byte
		altRef               byte
		alt                  float64
		hasLat, hasLng       bool
	)

	for i := 0; i < gpsNumEntries; i++ {
		entryStart := gpsPos + 2 + i*12
		if entryStart+12 > len(tiffData) {
			break
		}

		tag := order.Uint16(tiffData[entryStart : entryStart+2])
		fieldType := order.Uint16(tiffData[entryStart+2 : entryStart+4])
		count := order.Uint32(tiffData[entryStart+4 : entryStart+8])

		switch tag {
		case 0x0001:
			if count >= 1 {
				latRef = tiffData[entryStart+8]
			}
		case 0x0002:
			if parsed, ok := parseRationalArray3(fieldType, count, tiffData, entryStart, order); ok {
				latRatios = parsed
				hasLat = true
			}
		case 0x0003:
			if count >= 1 {
				lngRef = tiffData[entryStart+8]
			}
		case 0x0004:
			if parsed, ok := parseRationalArray3(fieldType, count, tiffData, entryStart, order); ok {
				lngRatios = parsed
				hasLng = true
			}
		case 0x0005:
			if count >= 1 {
				altRef = tiffData[entryStart+8]
			}
		case 0x0006:
			if val, ok := parseRational1(fieldType, count, tiffData, entryStart, order); ok {
				alt = val
			}
		}
	}

	if !hasLat || !hasLng {
		return nil, fmt.Errorf("incomplete GPS coordinates in EXIF")
	}

	validLatRef := latRef == 'N' || latRef == 'n' || latRef == 'S' || latRef == 's'
	validLngRef := lngRef == 'E' || lngRef == 'e' || lngRef == 'W' || lngRef == 'w'
	if !validLatRef || !validLngRef {
		return nil, fmt.Errorf("invalid or redacted GPS reference in EXIF")
	}

	gpsData := GPSData{
		Lat: ratioToDecimal(latRatios),
		Lng: ratioToDecimal(lngRatios),
		Alt: alt,
	}

	if math.IsNaN(gpsData.Lat) || math.IsInf(gpsData.Lat, 0) ||
		math.IsNaN(gpsData.Lng) || math.IsInf(gpsData.Lng, 0) ||
		gpsData.Lat < 0 || gpsData.Lat > 90 ||
		gpsData.Lng < 0 || gpsData.Lng > 180 {
		return nil, fmt.Errorf("out-of-range GPS coordinates in EXIF")
	}

	if latRef == 'S' || latRef == 's' {
		gpsData.Lat = -gpsData.Lat
	}
	if lngRef == 'W' || lngRef == 'w' {
		gpsData.Lng = -gpsData.Lng
	}
	if altRef == 1 {
		gpsData.Alt = -gpsData.Alt
	}
	// Android Scoped Storage / cameras without a GPS fix often write 0/1, 0/1, 0/1.
	if gpsData.Lat == 0 && gpsData.Lng == 0 {
		return nil, fmt.Errorf("zeroed GPS coordinates in EXIF")
	}

	return &gpsData, nil
}

func readASCIIField(fieldType uint16, count uint32, data []byte, entryStart int, order binary.ByteOrder) string {
	if fieldType != 2 || count == 0 {
		return ""
	}
	var raw []byte
	if count <= 4 {
		raw = data[entryStart+8 : entryStart+8+int(count)]
	} else {
		offset := int(order.Uint32(data[entryStart+8 : entryStart+12]))
		if offset < 0 || offset+int(count) > len(data) {
			return ""
		}
		raw = data[offset : offset+int(count)]
	}
	return strings.TrimSpace(strings.TrimRight(string(raw), "\x00"))
}

func parseExifDate(s string) (time.Time, bool) {
	if s == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{"2006:01:02 15:04:05", time.RFC3339, "2006-01-02 15:04:05"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func parseRationalArray3(fieldType uint16, count uint32, data []byte, entryStart int, order binary.ByteOrder) ([3]float64, bool) {
	var out [3]float64
	if fieldType != 5 || count != 3 {
		return out, false
	}
	offset := int(order.Uint32(data[entryStart+8 : entryStart+12]))
	if offset < 0 || offset+24 > len(data) {
		return out, false
	}
	for i := 0; i < 3; i++ {
		pos := offset + i*8
		num := order.Uint32(data[pos : pos+4])
		den := order.Uint32(data[pos+4 : pos+8])
		if den == 0 {
			return out, false
		}
		out[i] = float64(num) / float64(den)
	}
	return out, true
}

func parseRational1(fieldType uint16, count uint32, data []byte, entryStart int, order binary.ByteOrder) (float64, bool) {
	if fieldType != 5 || count != 1 {
		return 0, false
	}
	offset := int(order.Uint32(data[entryStart+8 : entryStart+12]))
	if offset < 0 || offset+8 > len(data) {
		return 0, false
	}
	num := order.Uint32(data[offset : offset+4])
	den := order.Uint32(data[offset+4 : offset+8])
	if den == 0 {
		return 0, false
	}
	return float64(num) / float64(den), true
}

func ratioToDecimal(ratios [3]float64) float64 {
	return ratios[0] + ratios[1]/60.0 + ratios[2]/3600.0
}
