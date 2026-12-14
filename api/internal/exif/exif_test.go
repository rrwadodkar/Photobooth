package exif

import (
	"bytes"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func buildSyntheticExifJPEG(order binary.ByteOrder, latRef, lngRef byte, lat, lng [3][2]uint32, alt [2]uint32) []byte {
	tiff := make([]byte, 256)
	if order == binary.LittleEndian {
		copy(tiff[0:2], "II")
	} else {
		copy(tiff[0:2], "MM")
	}
	order.PutUint16(tiff[2:4], 0x002A)
	order.PutUint32(tiff[4:8], 8) // IFD0 at offset 8

	// IFD0 at 8: 1 entry (GPSInfoIFDPointer 0x8825) -> 2 + 12 + 4 = 18 bytes -> next offset 26
	order.PutUint16(tiff[8:10], 1)
	order.PutUint16(tiff[10:12], 0x8825) // GPSInfoIFDPointer
	order.PutUint16(tiff[12:14], 4)      // LONG
	order.PutUint32(tiff[14:18], 1)
	order.PutUint32(tiff[18:22], 26) // GPS IFD at offset 26
	order.PutUint32(tiff[22:26], 0)  // next IFD = 0

	// GPS IFD at 26: 5 entries -> 2 + 5*12 + 4 = 66 bytes -> data area starts at 92
	gpsPos := 26
	order.PutUint16(tiff[gpsPos:gpsPos+2], 5)
	dataPos := 92

	writeEntry := func(idx int, tag, fieldType uint16, count, valOrOff uint32) {
		e := gpsPos + 2 + idx*12
		order.PutUint16(tiff[e:e+2], tag)
		order.PutUint16(tiff[e+2:e+4], fieldType)
		order.PutUint32(tiff[e+4:e+8], count)
		order.PutUint32(tiff[e+8:e+12], valOrOff)
	}
	writeASCII := func(idx int, tag uint16, ch byte) {
		e := gpsPos + 2 + idx*12
		order.PutUint16(tiff[e:e+2], tag)
		order.PutUint16(tiff[e+2:e+4], 2) // ASCII
		order.PutUint32(tiff[e+4:e+8], 2)
		tiff[e+8] = ch
		tiff[e+9] = 0
	}

	latOff := uint32(dataPos)
	for i := 0; i < 3; i++ {
		order.PutUint32(tiff[dataPos:dataPos+4], lat[i][0])
		order.PutUint32(tiff[dataPos+4:dataPos+8], lat[i][1])
		dataPos += 8
	}
	lngOff := uint32(dataPos)
	for i := 0; i < 3; i++ {
		order.PutUint32(tiff[dataPos:dataPos+4], lng[i][0])
		order.PutUint32(tiff[dataPos+4:dataPos+8], lng[i][1])
		dataPos += 8
	}
	altOff := uint32(dataPos)
	order.PutUint32(tiff[dataPos:dataPos+4], alt[0])
	order.PutUint32(tiff[dataPos+4:dataPos+8], alt[1])
	dataPos += 8

	writeASCII(0, 0x0001, latRef)
	writeEntry(1, 0x0002, 5, 3, latOff)
	writeASCII(2, 0x0003, lngRef)
	writeEntry(3, 0x0004, 5, 3, lngOff)
	writeEntry(4, 0x0006, 5, 1, altOff)

	tiff = tiff[:dataPos]

	// Wrap in JPEG SOI + APP0 (skipped) + APP1 ("Exif\0\0" + tiff) + EOI
	var jpeg bytes.Buffer
	jpeg.Write([]byte{0xFF, 0xD8})                         // SOI
	jpeg.Write([]byte{0xFF, 0xE0, 0x00, 0x04, 0x01, 0x02}) // APP0 dummy
	app1Payload := append([]byte("Exif\x00\x00"), tiff...)
	jpeg.Write([]byte{0xFF, 0xE1})
	_ = binary.Write(&jpeg, binary.BigEndian, uint16(len(app1Payload)+2))
	jpeg.Write(app1Payload)
	jpeg.Write([]byte{0xFF, 0xD9}) // EOI
	return jpeg.Bytes()
}

func TestExtractGPS_LittleAndBigEndian(t *testing.T) {
	dir := t.TempDir()

	tests := []struct {
		name    string
		order   binary.ByteOrder
		latRef  byte
		lngRef  byte
		wantLat float64
		wantLng float64
		wantAlt float64
	}{
		{
			name:    "little-endian_NE",
			order:   binary.LittleEndian,
			latRef:  'N',
			lngRef:  'E',
			wantLat: 37.7749,
			wantLng: 122.4194,
			wantAlt: 15.5,
		},
		{
			name:    "big-endian_SW",
			order:   binary.BigEndian,
			latRef:  'S',
			lngRef:  'W',
			wantLat: -37.7749,
			wantLng: -122.4194,
			wantAlt: 15.5,
		},
	}

	latDMS := [3][2]uint32{{37, 1}, {46, 1}, {2964, 100}}
	lngDMS := [3][2]uint32{{122, 1}, {25, 1}, {984, 100}}
	altRat := [2]uint32{31, 2}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := filepath.Join(dir, tc.name+".jpg")
			raw := buildSyntheticExifJPEG(tc.order, tc.latRef, tc.lngRef, latDMS, lngDMS, altRat)
			if err := os.WriteFile(p, raw, 0600); err != nil {
				t.Fatalf("write file: %v", err)
			}
			got, err := ExtractGPS(p)
			if err != nil {
				t.Fatalf("ExtractGPS failed: %v", err)
			}
			if math.Abs(got.Lat-tc.wantLat) > 1e-4 {
				t.Errorf("Lat = %v, want %v", got.Lat, tc.wantLat)
			}
			if math.Abs(got.Lng-tc.wantLng) > 1e-4 {
				t.Errorf("Lng = %v, want %v", got.Lng, tc.wantLng)
			}
			if math.Abs(got.Alt-tc.wantAlt) > 1e-4 {
				t.Errorf("Alt = %v, want %v", got.Alt, tc.wantAlt)
			}
		})
	}
}

func TestExtractGPS_NoExif(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "plain.jpg")
	if err := os.WriteFile(p, []byte{0xFF, 0xD8, 0xFF, 0xD9}, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := ExtractGPS(p); err == nil {
		t.Fatal("expected error for JPEG without EXIF")
	}
}

func TestExtractGPS_RejectsRedactedOrZeroGPS(t *testing.T) {
	dir := t.TempDir()

	// Case 1: Android Scoped Storage redacted GPS (0/0 rationals and \x00 refs)
	redactedDMS := [3][2]uint32{{0, 0}, {0, 0}, {0, 0}}
	p1 := filepath.Join(dir, "redacted.jpg")
	if err := os.WriteFile(p1, buildSyntheticExifJPEG(binary.BigEndian, 0, 0, redactedDMS, redactedDMS, [2]uint32{0, 0}), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := ExtractGPS(p1); err == nil {
		t.Fatalf("expected error for redacted 0/0 GPS, got %+v", got)
	}
	if meta, err := ExtractMetadata(p1); err == nil && meta.GPS != nil {
		t.Fatalf("expected nil GPS in ExtractMetadata for redacted GPS, got %+v", meta.GPS)
	}

	// Case 2: Null Island (0, 0) with zeroed 0/1 rationals
	zeroDMS := [3][2]uint32{{0, 1}, {0, 1}, {0, 1}}
	p2 := filepath.Join(dir, "null_island.jpg")
	if err := os.WriteFile(p2, buildSyntheticExifJPEG(binary.LittleEndian, 'N', 'E', zeroDMS, zeroDMS, [2]uint32{0, 1}), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := ExtractGPS(p2); err == nil {
		t.Fatalf("expected error for zeroed (0,0) GPS, got %+v", got)
	}
}
