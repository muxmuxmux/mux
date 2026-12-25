package api

import (
	"bytes"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
)

func TestOutboundVideoThumbnailIsBoundedJPEG(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct {
		name string
		size image.Rectangle
		pass bool
	}{
		{"valid", image.Rect(0, 0, 640, 360), true},
		{"too wide", image.Rect(0, 0, 641, 360), false},
		{"too tall", image.Rect(0, 0, 80, 641), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			if err := jpeg.Encode(&buf, image.NewRGBA(tc.size), nil); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, tc.name+".jpg")
			if err := os.WriteFile(path, buf.Bytes(), 0600); err != nil {
				t.Fatal(err)
			}
			data, info, err := readVideoThumbnail(path)
			if !tc.pass {
				if err == nil {
					t.Fatal("oversized preview accepted")
				}
			} else if err != nil || !bytes.Equal(data, buf.Bytes()) || info.Width != 640 || info.Height != 360 || info.MimeType != "image/jpeg" {
				t.Fatalf("preview result: %v, %v", info, err)
			}
		})
	}
	corrupt := filepath.Join(dir, "corrupt.jpg")
	if err := os.WriteFile(corrupt, []byte{255, 216, 255, 217}, 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := readVideoThumbnail(corrupt); err == nil {
		t.Fatal("invalid JPEG accepted")
	}
}
