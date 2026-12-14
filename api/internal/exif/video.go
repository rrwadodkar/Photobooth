package exif

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// VideoMeta extends PhotoMeta with duration for video files probed via ffprobe.
type VideoMeta struct {
	PhotoMeta
	DurationSeconds float64
}

type ffprobeOutput struct {
	Streams []struct {
		CodecType string            `json:"codec_type"`
		Width     int               `json:"width"`
		Height    int               `json:"height"`
		Tags      map[string]string `json:"tags"`
		SideData  []struct {
			Rotation json.Number `json:"rotation"`
		} `json:"side_data_list"`
	} `json:"streams"`
	Format struct {
		Duration string            `json:"duration"`
		Tags     map[string]string `json:"tags"`
	} `json:"format"`
}

var iso6709Re = regexp.MustCompile(`^([+-]\d+(?:\.\d+)?)([+-]\d+(?:\.\d+)?)([+-]\d+(?:\.\d+)?)?`)

func isValidVideoGPS(lat, lng float64) bool {
	return lat >= -90 && lat <= 90 && lng >= -180 && lng <= 180 && (lat != 0 || lng != 0)
}

func parseISO6709(raw string) *GPSData {
	m := iso6709Re.FindStringSubmatch(strings.TrimSpace(raw))
	if len(m) < 3 {
		return nil
	}
	lat, err1 := strconv.ParseFloat(m[1], 64)
	lng, err2 := strconv.ParseFloat(m[2], 64)
	if err1 != nil || err2 != nil || !isValidVideoGPS(lat, lng) {
		return nil
	}
	alt := 0.0
	if len(m) >= 4 && m[3] != "" {
		alt, _ = strconv.ParseFloat(m[3], 64)
	}
	return &GPSData{Lat: lat, Lng: lng, Alt: alt}
}

func tagLookupCI(tags map[string]string, keys ...string) string {
	for _, want := range keys {
		for k, v := range tags {
			if strings.EqualFold(k, want) && strings.TrimSpace(v) != "" {
				return strings.TrimSpace(v)
			}
		}
	}
	return ""
}

// ExtractVideoMetadata inspects a video file using ffprobe (when available) to
// extract dimensions (with rotation applied), duration, creation timestamp, GPS,
// and device make/model.
func ExtractVideoMetadata(filePath string) (*VideoMeta, error) {
	ffprobeBin, err := exec.LookPath("ffprobe")
	if err != nil {
		return nil, fmt.Errorf("ffprobe unavailable: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, ffprobeBin,
		"-v", "quiet",
		"-print_format", "json",
		"-show_format",
		"-show_streams",
		filePath,
	)
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("ffprobe %s: %w", filePath, err)
	}

	var parsed ffprobeOutput
	if err := json.Unmarshal(out, &parsed); err != nil {
		return nil, fmt.Errorf("parse ffprobe output: %w", err)
	}

	vm := &VideoMeta{}
	if parsed.Format.Duration != "" {
		if dur, perr := strconv.ParseFloat(parsed.Format.Duration, 64); perr == nil && dur > 0 {
			vm.DurationSeconds = dur
		}
	}

	if rawTime := tagLookupCI(parsed.Format.Tags, "creation_time", "com.apple.quicktime.creationdate"); rawTime != "" {
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05-0700", "2006-01-02 15:04:05"} {
			if t, terr := time.Parse(layout, rawTime); terr == nil {
				utc := t.UTC()
				vm.TakenAt = &utc
				break
			}
		}
	}
	if rawLoc := tagLookupCI(parsed.Format.Tags, "location", "location-eng", "com.apple.quicktime.location.ISO6709"); rawLoc != "" {
		if g := parseISO6709(rawLoc); g != nil {
			vm.GPS = g
		}
	}
	vm.Make = tagLookupCI(parsed.Format.Tags, "com.apple.quicktime.make", "com.android.manufacturer", "make")
	vm.Model = tagLookupCI(parsed.Format.Tags, "com.apple.quicktime.model", "com.android.model", "model")

	for _, st := range parsed.Streams {
		if st.CodecType != "video" || st.Width <= 0 || st.Height <= 0 {
			continue
		}
		w, h := st.Width, st.Height
		rot := 0
		if rawRot := tagLookupCI(st.Tags, "rotate"); rawRot != "" {
			rot, _ = strconv.Atoi(rawRot)
		}
		for _, sd := range st.SideData {
			if sd.Rotation != "" {
				if r, rerr := sd.Rotation.Int64(); rerr == nil {
					rot = int(r)
				}
			}
		}
		absRot := rot % 360
		if absRot < 0 {
			absRot = -absRot
		}
		if absRot == 90 || absRot == 270 {
			w, h = h, w
		}
		vm.Width = w
		vm.Height = h
		break
	}
	return vm, nil
}
