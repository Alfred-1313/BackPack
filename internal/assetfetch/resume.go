// Package assetfetch supports interrupted release downloads during installation.
// Callers still verify the complete asset against their release checksums.
package assetfetch

import (
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Do behaves like client.Do outside an installer session. During installation,
// partial release files are kept in the private directory assigned to the core.
func Do(client *http.Client, req *http.Request, limit int64) (*http.Response, error) {
	dir := os.Getenv("BP_INSTALL_DOWNLOAD_DIR")
	path := req.URL.Path
	name := filepath.Base(path)
	if dir == "" || !strings.Contains(path, "/releases/download/") ||
		strings.HasPrefix(name, "SHA256SUMS") || strings.HasSuffix(name, ".dgst") || strings.HasSuffix(name, ".sig") {
		return client.Do(req)
	}
	info, err := os.Lstat(dir)
	if err != nil || !filepath.IsAbs(dir) || !info.IsDir() || info.Mode().Perm() != 0700 {
		return nil, fmt.Errorf("installer download directory is unavailable or not private")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	// Ignore cache-busting queries used to refresh an expired GitHub redirect.
	key := fmt.Sprintf("%x", sha256.Sum256([]byte(req.URL.Host+path)))
	part, validatorFile := key+".part", key+".validator"
	validator, _ := root.ReadFile(validatorFile)
	var offset int64
	if info, err := root.Stat(part); err == nil && info.Mode().IsRegular() && info.Size() < limit && len(validator) > 0 {
		offset = info.Size()
	}
	request := req.Clone(req.Context())
	request.Header.Set("Accept-Encoding", "identity")
	if offset > 0 {
		request.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
		request.Header.Set("If-Range", string(validator))
	}
	resp, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	if offset > 0 && (resp.StatusCode == http.StatusRequestedRangeNotSatisfiable ||
		(resp.StatusCode == http.StatusPartialContent && !validTail(resp, offset, limit, string(validator)))) {
		resp.Body.Close()
		if err := root.Remove(part); err != nil {
			return nil, err
		}
		return Do(client, req, limit)
	}
	if resp.StatusCode != http.StatusOK && (resp.StatusCode != http.StatusPartialContent || offset == 0) {
		return resp, nil
	}
	defer resp.Body.Close()
	flags := os.O_RDWR | os.O_CREATE
	if resp.StatusCode == http.StatusOK {
		offset = 0
		flags |= os.O_TRUNC
	}
	if resp.ContentLength > limit-offset {
		return nil, fmt.Errorf("release asset %s exceeds its size limit", name)
	}
	file, err := root.OpenFile(part, flags, 0600)
	if err != nil {
		return nil, err
	}
	keepOpen := false
	defer func() {
		if !keepOpen {
			file.Close()
		}
	}()
	if offset == 0 {
		if err := root.WriteFile(validatorFile, []byte(responseValidator(resp)), 0600); err != nil {
			return nil, err
		}
	} else {
		fmt.Fprintf(os.Stderr, "Resuming %s at %d bytes\n", name, offset)
	}
	if _, err := file.Seek(offset, io.SeekStart); err != nil {
		return nil, err
	}
	n, err := io.Copy(file, io.LimitReader(resp.Body, limit-offset+1))
	if n > limit-offset {
		root.Remove(part)
		return nil, fmt.Errorf("release asset %s exceeds its size limit", name)
	}
	if err != nil {
		return nil, err
	}
	if resp.ContentLength >= 0 && n != resp.ContentLength {
		return nil, io.ErrUnexpectedEOF
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	// The next attempt must fetch again if the caller rejects the finished file.
	if err := root.Remove(part); err != nil {
		return nil, err
	}
	root.Remove(validatorFile)
	keepOpen = true
	result := *resp
	result.Body, result.ContentLength = file, offset+n
	result.Status, result.StatusCode = "200 OK", http.StatusOK
	result.Header = resp.Header.Clone()
	result.Header.Del("Content-Range")
	result.Header.Set("Content-Length", strconv.FormatInt(result.ContentLength, 10))
	return &result, nil
}

func responseValidator(resp *http.Response) string {
	etag := resp.Header.Get("ETag")
	if strings.HasPrefix(etag, "\"") && strings.HasSuffix(etag, "\"") {
		return etag
	}
	modified := resp.Header.Get("Last-Modified")
	if _, err := http.ParseTime(modified); err == nil {
		return modified
	}
	return ""
}

func validTail(resp *http.Response, offset, limit int64, validator string) bool {
	var start, end, total int64
	contentRange := resp.Header.Get("Content-Range")
	_, err := fmt.Sscanf(contentRange, "bytes %d-%d/%d", &start, &end, &total)
	return err == nil && start == offset && end >= start && end == total-1 && total <= limit &&
		contentRange == fmt.Sprintf("bytes %d-%d/%d", start, end, total) &&
		resp.ContentLength == total-offset && responseValidator(resp) == validator
}
