package storage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"

	"photobooth-api/internal/exif"
)

const defaultThumbMaxEdge = 480
const defaultAvatarSize = 192

// SavePhotoWithHash writes the uploaded content while computing its SHA-256 hex digest.
func (m *FileSystemManager) SavePhotoWithHash(userID, albumID, photoID uuid.UUID, content io.Reader) (string, string, error) {
	hasher := sha256.New()
	tee := io.TeeReader(content, hasher)
	path, err := m.SavePhoto(userID, albumID, photoID, tee)
	if err != nil {
		return "", "", err
	}
	return path, hex.EncodeToString(hasher.Sum(nil)), nil
}

// SaveNamedPhotoWithHash writes an image into BasePath/<album>/<filename><ext>
// while computing its SHA-256 hex digest.
func (m *FileSystemManager) SaveNamedPhotoWithHash(albumName, origFilename, ext string, photoID uuid.UUID, content io.Reader) (string, string, error) {
	path, hash, release, err := m.SaveNamedPhotoWithHashTracked(albumName, origFilename, ext, photoID, content)
	if release != nil {
		release()
	}
	return path, hash, err
}

// SaveNamedPhotoWithHashTracked behaves like SaveNamedPhotoWithHash, but keeps
// the destination path marked in-flight via IsInFlight until the caller invokes
// the returned release callback (typically after persisting to the database).
func (m *FileSystemManager) SaveNamedPhotoWithHashTracked(albumName, origFilename, ext string, photoID uuid.UUID, content io.Reader) (string, string, func(), error) {
	hasher := sha256.New()
	tee := io.TeeReader(content, hasher)
	path, release, err := m.saveNamedPhotoTracked(albumName, origFilename, ext, photoID, tee)
	if err != nil {
		return "", "", nil, err
	}
	return path, hex.EncodeToString(hasher.Sum(nil)), release, nil
}

// HashFile computes the SHA-256 hex digest of an existing file on disk.
func HashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	hasher := sha256.New()
	if _, err := io.Copy(hasher, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}

// ThumbnailPath returns the cached JPEG thumbnail path for a photo ID.
func (m *FileSystemManager) ThumbnailPath(photoID uuid.UUID) string {
	return filepath.Join(m.cacheRoot(), ".thumbs", photoID.String()+".jpg")
}

// FaceAvatarPath returns the cached JPEG avatar path for a person ID.
func (m *FileSystemManager) FaceAvatarPath(personID uuid.UUID) string {
	return filepath.Join(m.cacheRoot(), ".thumbs", "person_"+personID.String()+".jpg")
}

// DetectedFaceCropPath returns the cached JPEG crop path for a detected face ID.
func (m *FileSystemManager) DetectedFaceCropPath(faceID uuid.UUID) string {
	return filepath.Join(m.cacheRoot(), ".thumbs", "face_"+faceID.String()+".jpg")
}

// IsVideoExt reports whether a file path or extension belongs to a supported video format.
func IsVideoExt(pathOrExt string) bool {
	ext := strings.ToLower(filepath.Ext(pathOrExt))
	if ext == "" && strings.HasPrefix(pathOrExt, ".") {
		ext = strings.ToLower(pathOrExt)
	}
	switch ext {
	case ".mp4", ".m4v", ".mov", ".webm", ".mkv", ".3gp", ".3g2", ".avi":
		return true
	default:
		return false
	}
}

func generateVideoThumbnail(srcPath, thumbPath string) error {
	ffmpegBin, err := exec.LookPath("ffmpeg")
	if err != nil {
		return fmt.Errorf("ffmpeg unavailable for video thumbnail: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(thumbPath), 0755); err != nil {
		return err
	}
	tmp := fmt.Sprintf("%s.tmp.%d.jpg", thumbPath, time.Now().UnixNano())
	defer os.Remove(tmp)

	scaleFilter := fmt.Sprintf("scale=%d:-2:force_original_aspect_ratio=decrease", defaultThumbMaxEdge)
	for _, seek := range []string{"1", "0"} {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		cmd := exec.CommandContext(ctx, ffmpegBin,
			"-y", "-ss", seek, "-i", srcPath,
			"-frames:v", "1", "-vf", scaleFilter, "-q:v", "4",
			tmp,
		)
		_ = cmd.Run()
		cancel()
		if info, serr := os.Stat(tmp); serr == nil && info.Size() > 0 {
			return os.Rename(tmp, thumbPath)
		}
	}
	return fmt.Errorf("ffmpeg did not produce video thumbnail for %s", srcPath)
}

// EnsureThumbnail returns a cached JPEG thumbnail path for srcPath, generating
// it lazily if missing and honoring EXIF orientation (or extracting a frame for videos).
func (m *FileSystemManager) EnsureThumbnail(photoID uuid.UUID, srcPath string) (string, error) {
	thumbPath := m.ThumbnailPath(photoID)
	if info, err := os.Stat(thumbPath); err == nil && info.Size() > 0 {
		return thumbPath, nil
	}

	if IsVideoExt(srcPath) {
		if err := generateVideoThumbnail(srcPath, thumbPath); err != nil {
			return "", err
		}
		return thumbPath, nil
	}

	src, err := decodeAndOrient(srcPath)
	if err != nil {
		return "", err
	}

	dst := resizeMaxEdge(src, defaultThumbMaxEdge)
	if err := writeJPEGAtomic(thumbPath, dst, 84); err != nil {
		return "", err
	}
	return thumbPath, nil
}

// EnsureFaceAvatar crops a square JPEG avatar around normalized box [x,y,w,h] (with padding).
func (m *FileSystemManager) EnsureFaceAvatar(personID uuid.UUID, srcPath string, box [4]float64) (string, error) {
	return cropFaceSquare(m.FaceAvatarPath(personID), srcPath, box)
}

// EnsureDetectedFaceCrop crops a square JPEG thumbnail for a single detected face ID.
func (m *FileSystemManager) EnsureDetectedFaceCrop(faceID uuid.UUID, srcPath string, box [4]float64) (string, error) {
	return cropFaceSquare(m.DetectedFaceCropPath(faceID), srcPath, box)
}

func cropFaceSquare(outPath, srcPath string, box [4]float64) (string, error) {
	if info, err := os.Stat(outPath); err == nil && info.Size() > 0 {
		return outPath, nil
	}

	src, err := decodeAndOrient(srcPath)
	if err != nil {
		return "", err
	}

	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 {
		return "", fmt.Errorf("empty image")
	}

	// Expand box by 45% padding and square it around center.
	cx := (box[0] + box[2]/2) * float64(sw)
	cy := (box[1] + box[3]/2) * float64(sh)
	side := math.Max(box[2]*float64(sw), box[3]*float64(sh)) * 1.45
	if side < 32 {
		side = math.Min(float64(sw), float64(sh)) * 0.4
	}
	x0 := clampInt(int(math.Round(cx-side/2)), 0, sw-1)
	y0 := clampInt(int(math.Round(cy-side/2)), 0, sh-1)
	x1 := clampInt(int(math.Round(cx+side/2)), x0+1, sw)
	y1 := clampInt(int(math.Round(cy+side/2)), y0+1, sh)

	cw, ch := x1-x0, y1-y0
	crop := image.NewNRGBA(image.Rect(0, 0, cw, ch))
	for y := 0; y < ch; y++ {
		for x := 0; x < cw; x++ {
			c := color.NRGBAModel.Convert(src.At(b.Min.X+x0+x, b.Min.Y+y0+y)).(color.NRGBA)
			crop.SetNRGBA(x, y, c)
		}
	}
	dst := resizeExact(crop, defaultAvatarSize, defaultAvatarSize)
	if err := writeJPEGAtomic(outPath, dst, 86); err != nil {
		return "", err
	}
	return outPath, nil
}

// DeleteFaceAvatar invalidates a person's cached face avatar.
func (m *FileSystemManager) DeleteFaceAvatar(personID uuid.UUID) {
	_ = os.Remove(m.FaceAvatarPath(personID))
}

// DeleteThumbnail removes a cached thumbnail if present (best-effort).
func (m *FileSystemManager) DeleteThumbnail(photoID uuid.UUID) {
	_ = os.Remove(m.ThumbnailPath(photoID))
}

func decodeAndOrient(srcPath string) (image.Image, error) {
	f, err := os.Open(srcPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	src, _, err := image.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("decode image: %w", err)
	}
	if pm, err := exif.ExtractMetadata(srcPath); err == nil && pm != nil && pm.Orientation >= 2 && pm.Orientation <= 8 {
		src = applyOrientation(src, pm.Orientation)
	}
	return src, nil
}

func writeJPEGAtomic(path string, img image.Image, quality int) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return fmt.Errorf("create thumbs dir: %w", err)
	}
	tmpPath := path + ".tmp"
	out, err := os.Create(tmpPath)
	if err != nil {
		return fmt.Errorf("create temp image: %w", err)
	}
	if err := jpeg.Encode(out, img, &jpeg.Options{Quality: quality}); err != nil {
		out.Close()
		os.Remove(tmpPath)
		return fmt.Errorf("encode jpeg: %w", err)
	}
	if err := out.Close(); err != nil {
		os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		os.Remove(tmpPath)
		return err
	}
	return nil
}

// applyOrientation transforms an image according to EXIF Orientation tags 2..8.
func applyOrientation(src image.Image, orient int) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if orient <= 1 || w <= 0 || h <= 0 {
		return src
	}

	dw, dh := w, h
	if orient >= 5 {
		dw, dh = h, w
	}
	dst := image.NewNRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.NRGBAModel.Convert(src.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
			var dx, dy int
			switch orient {
			case 2: // flip H
				dx, dy = w-1-x, y
			case 3: // rotate 180
				dx, dy = w-1-x, h-1-y
			case 4: // flip V
				dx, dy = x, h-1-y
			case 5: // transpose
				dx, dy = y, x
			case 6: // rotate 90 CW
				dx, dy = h-1-y, x
			case 7: // transverse
				dx, dy = h-1-y, w-1-x
			case 8: // rotate 270 CW
				dx, dy = y, w-1-x
			default:
				dx, dy = x, y
			}
			dst.SetNRGBA(dx, dy, c)
		}
	}
	return dst
}

func resizeMaxEdge(src image.Image, maxEdge int) image.Image {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 {
		return src
	}
	if sw <= maxEdge && sh <= maxEdge {
		return src
	}

	var dw, dh int
	if sw >= sh {
		dw = maxEdge
		dh = max(1, int(math.Round(float64(sh)*float64(maxEdge)/float64(sw))))
	} else {
		dh = maxEdge
		dw = max(1, int(math.Round(float64(sw)*float64(maxEdge)/float64(sh))))
	}
	return resizeExact(src, dw, dh)
}

func resizeExact(src image.Image, dw, dh int) image.Image {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 || dw <= 0 || dh <= 0 {
		return src
	}
	dst := image.NewNRGBA(image.Rect(0, 0, dw, dh))
	scaleX := float64(sw) / float64(dw)
	scaleY := float64(sh) / float64(dh)

	for y := 0; y < dh; y++ {
		sy := (float64(y)+0.5)*scaleY - 0.5
		y0 := clampInt(int(math.Floor(sy)), 0, sh-1)
		y1 := clampInt(y0+1, 0, sh-1)
		fy := sy - float64(y0)
		if fy < 0 {
			fy = 0
		}

		for x := 0; x < dw; x++ {
			sx := (float64(x)+0.5)*scaleX - 0.5
			x0 := clampInt(int(math.Floor(sx)), 0, sw-1)
			x1 := clampInt(x0+1, 0, sw-1)
			fx := sx - float64(x0)
			if fx < 0 {
				fx = 0
			}

			c00 := color.NRGBAModel.Convert(src.At(b.Min.X+x0, b.Min.Y+y0)).(color.NRGBA)
			c10 := color.NRGBAModel.Convert(src.At(b.Min.X+x1, b.Min.Y+y0)).(color.NRGBA)
			c01 := color.NRGBAModel.Convert(src.At(b.Min.X+x0, b.Min.Y+y1)).(color.NRGBA)
			c11 := color.NRGBAModel.Convert(src.At(b.Min.X+x1, b.Min.Y+y1)).(color.NRGBA)

			dst.SetNRGBA(x, y, color.NRGBA{
				R: bilerp(c00.R, c10.R, c01.R, c11.R, fx, fy),
				G: bilerp(c00.G, c10.G, c01.G, c11.G, fx, fy),
				B: bilerp(c00.B, c10.B, c01.B, c11.B, fx, fy),
				A: 255,
			})
		}
	}
	return dst
}

func bilerp(c00, c10, c01, c11 uint8, fx, fy float64) uint8 {
	top := float64(c00)*(1-fx) + float64(c10)*fx
	bot := float64(c01)*(1-fx) + float64(c11)*fx
	v := math.Round(top*(1-fy) + bot*fy)
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(v)
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
