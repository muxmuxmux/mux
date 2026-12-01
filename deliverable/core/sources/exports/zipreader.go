package exports

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
)

const zipReadBlock = 256 << 10
const zipReadBudget = 256 << 20
const zipMaxObject = 1 << 40

var ErrArchiveTransport = errors.New("The provider could not deliver the export")
var ErrArchiveUnavailable = errors.New("The provider archive is no longer available")

// ZipRangeReader is an io.ReaderAt and io.ReadSeeker over a single provider ZIP.
// It caches one small range and never writes the source archive to disk.
type ZipRangeReader struct {
	ctx         context.Context
	client      *http.Client
	location    string
	headers     http.Header
	start, size int64
	position    int64
	bytes       int64
	etag        string
	modified    string
	buffer      []byte
}

func OpenZipRanges(ctx context.Context, client *http.Client, location string, headers http.Header) (*ZipRangeReader, error) {
	reader := &ZipRangeReader{ctx: ctx, client: client, location: location, headers: headers}
	if err := reader.load(0); err != nil {
		return nil, err
	}
	return reader, nil
}

func (r *ZipRangeReader) load(offset int64) error {
	end := offset + zipReadBlock - 1
	if r.size > 0 {
		end = min(end, r.size-1)
	}
	req, err := http.NewRequestWithContext(r.ctx, http.MethodGet, r.location, nil)
	if err != nil {
		return ErrArchiveTransport
	}
	req.Header = r.headers.Clone()
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", offset, end))
	req.Header.Set("Accept-Encoding", "identity")
	if r.etag != "" {
		req.Header.Set("If-Range", r.etag)
	} else if r.modified != "" {
		req.Header.Set("If-Range", r.modified)
	}
	response, err := r.client.Do(req)
	if err != nil {
		if errors.Is(err, ErrUntrustedURL) {
			return ErrUntrustedURL
		}
		return ErrArchiveTransport
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusOK:
		return ErrNoRanges
	case http.StatusUnauthorized:
		return ErrSignIn
	case http.StatusNotFound, http.StatusGone:
		return ErrArchiveUnavailable
	case http.StatusPartialContent:
	default:
		return ErrArchiveTransport
	}
	first, last, total, ok := ContentRange(response.Header.Get("Content-Range"))
	encoded := response.Header.Get("Content-Encoding")
	etag, modified := response.Header.Get("ETag"), response.Header.Get("Last-Modified")
	if !ok || total < 22 || total > zipMaxObject || first != offset || last < first || last != min(end, total-1) ||
		(encoded != "" && encoded != "identity") ||
		(r.size > 0 && (total != r.size || etag != r.etag || modified != r.modified)) {
		return ErrNoRanges
	}
	length := last - first + 1
	if length > zipReadBudget-r.bytes {
		return ErrArchiveTransport
	}
	buf, err := io.ReadAll(io.LimitReader(response.Body, length+1))
	if err != nil || int64(len(buf)) != length {
		return ErrArchiveTransport
	}
	r.bytes += length
	r.buffer, r.size, r.start, r.etag, r.modified = buf, total, offset, etag, modified
	return nil
}

func (r *ZipRangeReader) ReadAt(p []byte, position int64) (n int, err error) {
	if position < 0 {
		return 0, ErrNoRanges
	}
	for len(p) != 0 {
		if position >= r.size {
			return n, io.EOF
		}
		if position < r.start || position >= r.start+int64(len(r.buffer)) {
			if err = r.load(position / zipReadBlock * zipReadBlock); err != nil {
				return n, err
			}
		}
		copied := copy(p, r.buffer[position-r.start:])
		n += copied
		position += int64(copied)
		p = p[copied:]
	}
	return n, nil
}

func (r *ZipRangeReader) Read(p []byte) (int, error) {
	n, err := r.ReadAt(p, r.position)
	r.position += int64(n)
	return n, err
}

func (r *ZipRangeReader) Seek(offset int64, whence int) (int64, error) {
	var base int64
	switch whence {
	case io.SeekStart:
	case io.SeekCurrent:
		base = r.position
	case io.SeekEnd:
		base = r.size
	default:
		return 0, ErrNoRanges
	}
	if offset < -base || offset > r.size-base {
		return 0, ErrNoRanges
	}
	r.position = base + offset
	return r.position, nil
}
