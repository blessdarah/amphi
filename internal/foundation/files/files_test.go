package files

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

var now = time.Date(2026, 11, 24, 9, 0, 0, 0, time.UTC)

func TestNewSlot(t *testing.T) {
	id, tenant, owner := uuid.New(), uuid.New(), uuid.New()
	tests := []struct {
		name, purpose, file, ctype string
		size                       int64
		wantErr                    error // nil with bad true: any error
		bad                        bool
	}{
		{"pdf document", PurposeDocument, "bac.pdf", "application/pdf", 1000, nil, false},
		{"png evidence", PurposeEvidence, "note.png", "image/png", MaxBytes, nil, false},
		{"unknown purpose", "avatar", "a.png", "image/png", 10, nil, true},
		{"empty name", PurposeDocument, "  ", "application/pdf", 10, nil, true},
		{"long name", PurposeDocument, strings.Repeat("a", 201), "application/pdf", 10, nil, true},
		{"wrong type", PurposeDocument, "a.exe", "application/octet-stream", 10, ErrWrongType, true},
		{"empty file", PurposeDocument, "a.pdf", "application/pdf", 0, ErrTooLarge, true},
		{"too large", PurposeDocument, "a.pdf", "application/pdf", MaxBytes + 1, ErrTooLarge, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, err := New(id, tenant, owner, tt.purpose, tt.file, tt.ctype, tt.size, now)
			if tt.bad != (err != nil) || (tt.wantErr != nil && !errors.Is(err, tt.wantErr)) {
				t.Fatalf("err = %v, want bad=%v (%v)", err, tt.bad, tt.wantErr)
			}
			if err == nil && f.Status != StatusRequested {
				t.Fatalf("status = %s, want requested", f.Status)
			}
		})
	}
}

// The object key is built from ids only: a client's file name never becomes part of the path.
func TestNewKeyIgnoresName(t *testing.T) {
	id, tenant, owner := uuid.New(), uuid.New(), uuid.New()
	f, err := New(id, tenant, owner, PurposeDocument, `..\..\etc/passwd.pdf`, "application/pdf", 10, now)
	if err != nil {
		t.Fatal(err)
	}
	want := tenant.String() + "/document/" + owner.String() + "/" + id.String()
	if f.ObjectKey != want {
		t.Fatalf("key = %q, want %q", f.ObjectKey, want)
	}
	if f.FileName != "passwd.pdf" {
		t.Fatalf("name = %q, want the base name only", f.FileName)
	}
}

func TestConfirm(t *testing.T) {
	slot := func() File {
		f, err := New(uuid.New(), uuid.New(), uuid.New(), PurposeDocument, "a.pdf", "application/pdf", 100, now)
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	tests := []struct {
		name    string
		size    int64
		sniffed string
		trusted bool
		want    Status
		wantErr error
	}{
		{"untrusted stays uploaded", 100, "application/pdf", false, StatusUploaded, nil},
		{"trusted is clean", 100, "application/pdf", true, StatusClean, nil},
		{"size differs", 99, "application/pdf", true, "", ErrSizeMismatch},
		{"content isn't what was declared", 100, "image/png", true, "", ErrWrongType},
		{"over the limit", MaxBytes + 1, "application/pdf", true, "", ErrTooLarge},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := slot()
			err := f.Confirm(tt.size, tt.sniffed, tt.trusted, now)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if err == nil && f.Status != tt.want {
				t.Fatalf("status = %s, want %s", f.Status, tt.want)
			}
		})
	}
	f := slot()
	if err := f.Confirm(100, "application/pdf", true, now); err != nil {
		t.Fatal(err)
	}
	if err := f.Confirm(100, "application/pdf", true, now); !errors.Is(err, ErrWrongState) {
		t.Fatalf("second confirm: err = %v, want ErrWrongState", err)
	}
}
