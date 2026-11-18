package institution

import (
	"bytes"
	"testing"
)

func TestLogoTypeComesFromTheBytes(t *testing.T) {
	png := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 32)...)
	jpeg := append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, make([]byte, 32)...)
	webp := append([]byte("RIFF\x00\x00\x00\x00WEBPVP8 "), make([]byte, 16)...)
	for name, c := range map[string]struct {
		b    []byte
		want string
	}{"png": {png, "image/png"}, "jpeg": {jpeg, "image/jpeg"}, "webp": {webp, "image/webp"}} {
		l, err := Logo{FileName: " crest.png ", ContentType: "text/html", Bytes: c.b}.Check()
		if err != nil || l.ContentType != c.want || l.FileName != "crest.png" || len(l.SHA256) != 32 {
			t.Errorf("%s: %+v %v", name, l.ContentType, err)
		}
	}
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)
	if _, err := (Logo{FileName: "x.png", Bytes: svg}).Check(); err != ErrLogoType {
		t.Errorf("svg: %v", err)
	}
	if _, err := (Logo{Bytes: bytes.Repeat([]byte{0xFF, 0xD8, 0xFF}, MaxLogoBytes)}).Check(); err != ErrLogoTooLarge {
		t.Errorf("too large: %v", err)
	}
	if _, err := (Logo{}).Check(); err != ErrLogoTooLarge {
		t.Errorf("empty: %v", err)
	}
}
