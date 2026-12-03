package assetfetch

import (
	"context"
	"io"
	"net/http"
	"time"
)

type progressKey struct{}
type progressReporter func(asset string, received, total int64)

// WithProgress observes release asset transfers. An empty asset marks the
// end of the transfer, before the caller verifies and installs the file.
func WithProgress(ctx context.Context, report func(string, int64, int64)) context.Context {
	return context.WithValue(ctx, progressKey{}, progressReporter(report))
}

func observeProgress(req *http.Request, resp *http.Response, asset string) {
	report, _ := req.Context().Value(progressKey{}).(progressReporter)
	if report == nil {
		return
	}
	body := &progressBody{
		ReadCloser: resp.Body, report: report, asset: asset,
		total: max(0, resp.ContentLength), last: time.Now(),
	}
	resp.Body = body
	report(asset, 0, body.total)
}

type progressBody struct {
	io.ReadCloser
	report          progressReporter
	asset           string
	received, total int64
	last            time.Time
}

func (b *progressBody) Read(buf []byte) (int, error) {
	n, err := b.ReadCloser.Read(buf)
	b.received += int64(n)
	now := time.Now()
	if err != nil || (b.total > 0 && b.received >= b.total) || now.Sub(b.last) >= 150*time.Millisecond {
		b.report(b.asset, b.received, b.total)
		b.last = now
	}
	return n, err
}

func (b *progressBody) Close() error {
	err := b.ReadCloser.Close()
	b.report("", 0, 0)
	return err
}
