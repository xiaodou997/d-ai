package media

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"

	"xiaodou/dai/internal/ai/filestore"
	"xiaodou/dai/internal/ai/imageassets"
	"xiaodou/dai/internal/ai/workspace/ports"
)

type Source struct {
	Files  *filestore.Service
	Images *imageassets.Service
}

// Load uses the same locator and access checks for a preview and its version.
// Legacy remote URLs have no local proof of validity and require a fresh read.
func (s Source) Load(ctx context.Context, source ports.SourceSnapshot, metadataOnly bool) (ports.FileContent, error) {
	var out ports.FileContent
	if strings.HasPrefix(source.Ref, "media://") && s.Files != nil {
		f, typ, limit, err := s.Files.OpenWebTask(ctx, source.Ref, source.TaskID)
		if err != nil {
			return out, err
		}
		return readLocalImage(ctx, f, typ, limit, metadataOnly)
	}
	if source.InlineVersion != "" {
		out.Version = source.InlineVersion
		if metadataOnly {
			return out, nil
		}
		if len(source.Base64) > ((32<<20)+2)/3*4 {
			return out, os.ErrNotExist
		}
		data, err := base64.StdEncoding.DecodeString(source.Base64)
		out.Data, out.ContentType = data, http.DetectContentType(data)
		return out, err
	}
	rawURL := source.URL
	u, err := url.Parse(rawURL)
	if err != nil {
		return out, os.ErrNotExist
	}
	variant := source.Variant
	if variant == "" {
		variant = "original"
	}
	var asset imageassets.Asset
	if strings.HasPrefix(u.Path, "/runtime/v1/images/tasks/") && s.Images != nil {
		asset, err = s.Images.TaskAsset(source.TaskID, source.OutputIndex, variant)
	} else if strings.HasPrefix(u.Path, "/runtime/v1/images/assets/") && s.Images != nil {
		id := strings.TrimPrefix(u.Path, "/runtime/v1/images/assets/")
		if strings.Contains(id, "/") {
			return out, os.ErrNotExist
		}
		asset, err = s.Images.EphemeralAsset(id, u.Query().Get("key"))
	} else {
		if metadataOnly {
			return out, nil
		}
		out.Data, out.ContentType, err = imageassets.DownloadExternalImage(ctx, rawURL)
		if err == nil {
			out.Version = fmt.Sprintf("remote-%x", sha256.Sum256(out.Data))
		}
		return out, err
	}
	if err != nil {
		return out, err
	}
	f, err := os.Open(asset.Path)
	if err != nil {
		return out, err
	}
	return readLocalImage(ctx, f, asset.ContentType, 32<<20, metadataOnly)
}

func readLocalImage(ctx context.Context, f *os.File, typ string, limit int64, metadataOnly bool) (ports.FileContent, error) {
	defer f.Close()
	var out ports.FileContent
	info, err := f.Stat()
	if err != nil {
		return out, err
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > limit {
		return out, os.ErrNotExist
	}
	// Local image writers publish immutable files by rename. Scope the
	// validator to the opened representation without revealing its locator.
	key := fmt.Sprintf("%s\x00%s\x00%d\x00%d", f.Name(), typ, info.Size(), info.ModTime().UnixNano())
	out.Version = fmt.Sprintf("%x", sha256.Sum256([]byte(key)))
	out.ContentType = typ
	if !metadataOnly {
		out.Data, err = io.ReadAll(io.LimitReader(f, limit+1))
		if err != nil {
			return out, err
		}
		if int64(len(out.Data)) != info.Size() {
			return out, os.ErrNotExist
		}
	}
	return out, ctx.Err()
}
