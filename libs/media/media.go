// Package media stores and validates the image files Bumped keeps for
// restaurant photos. It is deliberately infrastructure-free: files live in
// a plain directory (configured via the MEDIA_DIR environment variable,
// backed by the deployment's existing volume) and an object store can
// replace it later without changing the database schema. Everything in
// here is best-effort infrastructure: failures are returned to callers,
// which decide how loudly to complain.
package media

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// MaxImageBytes caps a single stored image so a runaway ingest cannot fill
// the volume.
const MaxImageBytes = 15 << 20

// ErrUnsupportedType signals that the bytes are not one of the accepted
// image formats.
var ErrUnsupportedType = errors.New("image type not supported (want jpeg, png, webp, or gif)")

// ErrNotConfigured signals that no media directory is configured.
var ErrNotConfigured = errors.New("media storage is not configured (set MEDIA_DIR)")

// allowedTypes maps a sniffed content type to the file extension Bumped
// generates for it. Client-supplied filenames are never trusted.
var allowedTypes = map[string]string{
	"image/jpeg": ".jpg",
	"image/png":  ".png",
	"image/webp": ".webp",
	"image/gif":  ".gif",
}

// CheckURL rejects anything that is not an http(s) URL with a host, so
// stored photo URLs can never become javascript:, file:, or data: URIs.
func CheckURL(raw string) error {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return fmt.Errorf("invalid URL: %w", err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return errors.New("URL must use http or https")
	}
	if parsed.Host == "" {
		return errors.New("URL must include a host")
	}
	return nil
}

// SaveBytes validates data as an image and writes it under dir with a
// generated name. It returns the stored file's name relative to dir and
// the sniffed content type.
func SaveBytes(dir string, data []byte) (string, string, error) {
	if strings.TrimSpace(dir) == "" {
		return "", "", ErrNotConfigured
	}
	if len(data) == 0 {
		return "", "", errors.New("image is empty")
	}
	if len(data) > MaxImageBytes {
		return "", "", fmt.Errorf("image exceeds the %d byte limit", MaxImageBytes)
	}

	sniff := data
	if len(sniff) > 512 {
		sniff = sniff[:512]
	}
	contentType := http.DetectContentType(sniff)
	ext, ok := allowedTypes[contentType]
	if !ok {
		return "", "", ErrUnsupportedType
	}

	name, err := randomName(ext)
	if err != nil {
		return "", "", err
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", "", err
	}
	if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
		return "", "", err
	}
	return name, contentType, nil
}

// SaveURL downloads raw (must pass CheckURL) and stores the result like
// SaveBytes. The download is bounded by MaxImageBytes and a request
// timeout so a slow or hostile source cannot wedge the caller.
func SaveURL(ctx context.Context, dir, raw string) (string, string, error) {
	if err := CheckURL(raw); err != nil {
		return "", "", err
	}

	client := &http.Client{Timeout: 15 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return "", "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", "", fmt.Errorf("download failed with status %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxImageBytes+1))
	if err != nil {
		return "", "", err
	}
	if len(data) > MaxImageBytes {
		return "", "", fmt.Errorf("image exceeds the %d byte limit", MaxImageBytes)
	}
	return SaveBytes(dir, data)
}

// FullPath resolves a stored relative path under dir for reading, refusing
// absolute paths and traversal outside dir.
func FullPath(dir, rel string) (string, error) {
	if strings.TrimSpace(dir) == "" {
		return "", ErrNotConfigured
	}
	if rel == "" || filepath.IsAbs(rel) {
		return "", errors.New("invalid stored path")
	}
	// Prefixing with a separator turns "../etc/passwd" into a rooted path
	// that Clean collapses back inside the tree instead of escaping it.
	cleaned := filepath.Clean(string(filepath.Separator) + filepath.ToSlash(rel))
	full := filepath.Join(dir, cleaned)
	root := filepath.Clean(dir)
	if full != root && !strings.HasPrefix(full, root+string(filepath.Separator)) {
		return "", errors.New("stored path escapes the media directory")
	}
	return full, nil
}

// randomName returns a random, collision-resistant file name with ext.
func randomName(ext string) (string, error) {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf[:]) + ext, nil
}
