package local

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"xiaodou/dai/internal/ai/workspace/ports"
)

type AssetBlobs struct {
	root      string
	sweepMu   sync.Mutex
	nextSweep time.Time
}

var _ ports.AssetBlobs = (*AssetBlobs)(nil)

func NewAssetBlobs(root string) (*AssetBlobs, error) {
	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}
	return &AssetBlobs{root: root}, nil
}
func (s *AssetBlobs) path(id, variant string) (string, error) {
	u, e := uuid.Parse(id)
	if e != nil || (variant != "original" && variant != "preview") {
		return "", fmt.Errorf("invalid blob identifier")
	}
	return filepath.Join(s.root, u.String()+"."+variant), nil
}
func (s *AssetBlobs) Put(ctx context.Context, id, variant string, data []byte) error {
	path, e := s.path(id, variant)
	if e != nil {
		return e
	}
	if e = ctx.Err(); e != nil {
		return e
	}
	f, e := os.CreateTemp(s.root, ".upload-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if _, e = f.Write(data); e != nil {
		return e
	}
	if e = f.Sync(); e != nil {
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	if e = ctx.Err(); e != nil {
		return e
	}
	return os.Rename(f.Name(), path)
}
func (s *AssetBlobs) Read(ctx context.Context, id, variant string, limit int64) ([]byte, error) {
	path, e := s.path(id, variant)
	if e != nil {
		return nil, e
	}
	if e = ctx.Err(); e != nil {
		return nil, e
	}
	f, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil {
		return nil, e
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, fmt.Errorf("blob exceeds size limit")
	}
	raw, e := io.ReadAll(io.LimitReader(f, limit+1))
	if e != nil {
		return nil, e
	}
	if int64(len(raw)) > limit {
		return nil, fmt.Errorf("blob exceeds size limit")
	}
	return raw, ctx.Err()
}
func (s *AssetBlobs) Preview(ctx context.Context, id string, data []byte) (int, int, error) {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return 0, 0, err
	}
	b := img.Bounds()
	width, height := b.Dx(), b.Dy()
	w, h := width, height
	if w > 512 {
		h = h * 512 / w
		w = 512
	}
	if h > 512 {
		w = w * 512 / h
		h = 512
	}
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	thumb := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		if err := ctx.Err(); err != nil {
			return 0, 0, err
		}
		for x := 0; x < w; x++ {
			r, g, bl, a := img.At(b.Min.X+x*width/w, b.Min.Y+y*height/h).RGBA()
			thumb.SetRGBA(x, y, color.RGBA{R: uint8((r + 65535 - a) >> 8), G: uint8((g + 65535 - a) >> 8), B: uint8((bl + 65535 - a) >> 8), A: 255})
		}
	}
	var out bytes.Buffer
	if err = jpeg.Encode(&out, thumb, &jpeg.Options{Quality: 85}); err != nil {
		return 0, 0, err
	}
	return width, height, s.Put(ctx, id, "preview", out.Bytes())
}
func (s *AssetBlobs) Remove(ctx context.Context, id string) error {
	for _, variant := range []string{"original", "preview"} {
		if err := ctx.Err(); err != nil {
			return err
		}
		p, e := s.path(id, variant)
		if e != nil {
			return e
		}
		if e = os.Remove(p); e != nil && !os.IsNotExist(e) {
			return e
		}
	}
	return nil
}
func (s *AssetBlobs) SweepTemps(ctx context.Context) error {
	s.sweepMu.Lock()
	defer s.sweepMu.Unlock()
	if time.Now().Before(s.nextSweep) {
		return nil
	}
	items, e := os.ReadDir(s.root)
	if e != nil {
		return e
	}
	for _, f := range items {
		if e = ctx.Err(); e != nil {
			return e
		}
		if !strings.HasPrefix(f.Name(), ".upload-") {
			continue
		}
		info, e := f.Info()
		if e != nil {
			return e
		}
		if info.ModTime().Before(time.Now().Add(-24 * time.Hour)) {
			if e = os.Remove(filepath.Join(s.root, f.Name())); e != nil && !os.IsNotExist(e) {
				return e
			}
		}
	}
	s.nextSweep = time.Now().Add(time.Hour)
	return nil
}
