package server

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// testS3Server is an in-memory S3 endpoint for tests that need real storage
// behaviour (upload, stat, read, delete).
//
// Tests must never talk to the bucket the deployed app uses. The disposable
// database hides the row a test creates, but an object written to the real
// bucket survives the test and is adopted by the next production scan, so test
// uploads would show up as real songs in the catalogue.
func testS3Server(t *testing.T, bucket string) *httptest.Server {
	t.Helper()

	var mu sync.Mutex
	objects := map[string][]byte{}
	modified := map[string]time.Time{}
	prefix := "/" + bucket

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()

		// Region discovery, requested before the first signed call.
		if r.URL.Query().Has("location") {
			w.Header().Set("Content-Type", "application/xml")
			io.WriteString(w, `<LocationConstraint xmlns="http://s3.amazonaws.com/doc/2006-03-01/">us-east-1</LocationConstraint>`)
			return
		}

		key := strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, prefix), "/")

		switch {
		case r.Method == http.MethodPut:
			body, err := io.ReadAll(r.Body)
			if err != nil {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			// minio signs uploads with SigV4 streaming, so the payload arrives
			// chunk-framed. Store the decoded bytes, not the framing.
			if strings.HasPrefix(r.Header.Get("X-Amz-Content-Sha256"), "STREAMING-") {
				decoded, derr := decodeAWSChunked(body)
				if derr != nil {
					t.Logf("decode chunked body: %v", derr)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				body = decoded
			}
			objects[key] = body
			modified[key] = time.Now().UTC()
			w.Header().Set("ETag", `"test"`)
			w.WriteHeader(http.StatusOK)

		case r.Method == http.MethodHead:
			data, ok := objects[key]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Length", fmt.Sprint(len(data)))
			w.Header().Set("Last-Modified", modified[key].Format(http.TimeFormat))
			w.WriteHeader(http.StatusOK)

		case r.Method == http.MethodDelete:
			delete(objects, key)
			delete(modified, key)
			w.WriteHeader(http.StatusNoContent)

		case r.Method == http.MethodGet && key == "":
			var b strings.Builder
			b.WriteString(`<ListBucketResult><IsTruncated>false</IsTruncated>`)
			for k := range objects {
				fmt.Fprintf(&b, `<Contents><Key>%s</Key><Size>%d</Size><LastModified>%s</LastModified></Contents>`,
					k, len(objects[k]), modified[k].Format(time.RFC3339))
			}
			b.WriteString(`</ListBucketResult>`)
			w.Header().Set("Content-Type", "application/xml")
			io.WriteString(w, b.String())

		case r.Method == http.MethodGet:
			data, ok := objects[key]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("ETag", `"test"`)
			w.Header().Set("Accept-Ranges", "bytes")
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("Content-Length", fmt.Sprint(len(data)))
			w.Header().Set("Last-Modified", modified[key].Format(http.TimeFormat))
			w.WriteHeader(http.StatusOK)
			w.Write(data)

		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// decodeAWSChunked strips the SigV4 streaming-payload framing:
//
//	<hex-size>;chunk-signature=<sig>\r\n<bytes>\r\n ... 0;chunk-signature=<sig>\r\n\r\n
func decodeAWSChunked(body []byte) ([]byte, error) {
	var out []byte
	for {
		eol := bytes.Index(body, []byte("\r\n"))
		if eol < 0 {
			return nil, fmt.Errorf("malformed chunk header")
		}
		header := string(body[:eol])
		body = body[eol+2:]

		sizeHex := header
		if semi := strings.Index(header, ";"); semi >= 0 {
			sizeHex = header[:semi]
		}
		size, err := strconv.ParseInt(strings.TrimSpace(sizeHex), 16, 64)
		if err != nil {
			return nil, fmt.Errorf("chunk size %q: %w", sizeHex, err)
		}
		if size == 0 {
			return out, nil
		}
		if int64(len(body)) < size+2 {
			return nil, fmt.Errorf("chunk truncated")
		}
		out = append(out, body[:size]...)
		body = body[size+2:]
	}
}
