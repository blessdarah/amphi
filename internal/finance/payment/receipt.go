package payment

import (
	"bytes"
	"crypto/rand"
	"encoding/base32"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"rsc.io/qr"

	"unisys/internal/platform/apperr"
	"unisys/internal/platform/money"
)

var (
	ErrReceiptNotFound = apperr.NotFound("receipt.not_found")
	ErrReceiptNotReady = apperr.Conflict("receipt.not_ready")
)

// ReceiptPart is how much of the payment went to one instalment.
type ReceiptPart struct {
	Seq    int   `json:"seq"`
	Amount int64 `json:"amount"`
}

// Receipt is immutable, one per confirmed payment, with a number unique per school and
// sequential per year (BR-FIN-003) and an unguessable verification code (ADR-012).
type Receipt struct {
	ID               uuid.UUID
	PaymentID        uuid.UUID
	StudentID        uuid.UUID
	Number           string
	VerificationCode string
	HolderName       string
	Matricule        string
	Amount           money.XAF
	Channel          Channel
	Parts            []ReceiptPart
	BalanceAfter     money.XAF
	Status           string
	IssuedAt         time.Time
}

// ReceiptNumber formats RCT-2026-000123.
func ReceiptNumber(year int, value int64) string { return fmt.Sprintf("RCT-%d-%06d", year, value) }

// NewVerificationCode is 128 random bits in base32.
func NewVerificationCode() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b)), nil
}

// ReceiptLabels are the printed words, in the reader's language.
type ReceiptLabels struct {
	Title, Number, Student, Matricule, Amount, Method, Date, Instalment, Balance, Verify string
	Channels                                                                             map[Channel]string
}

// RenderReceiptPDF draws a one-page A4 receipt with a QR code to the verification page. It uses
// only the data stored on the receipt, so it prints the same every time.
func RenderReceiptPDF(r Receipt, school, verifyURL string, l ReceiptLabels) ([]byte, error) {
	code, err := qr.Encode(verifyURL, qr.M)
	if err != nil {
		return nil, fmt.Errorf("receipt: qr: %w", err)
	}
	var c bytes.Buffer
	text := func(x, y, size int, bold bool, s string) {
		font := "F1"
		if bold {
			font = "F2"
		}
		fmt.Fprintf(&c, "BT /%s %d Tf %d %d Td (%s) Tj ET\n", font, size, x, y, pdfText(s))
	}
	row := func(y int, label, value string) {
		text(56, y, 11, false, label)
		text(220, y, 11, true, value)
	}
	text(56, 780, 18, true, school)
	text(56, 752, 14, false, l.Title)
	c.WriteString("0.8 G 56 738 m 539 738 l S 0 G\n")
	y := 710
	row(y, l.Number, r.Number)
	y -= 24
	row(y, l.Student, r.HolderName)
	y -= 24
	row(y, l.Matricule, r.Matricule)
	y -= 24
	row(y, l.Amount, r.Amount.String())
	y -= 24
	row(y, l.Method, l.Channels[r.Channel])
	y -= 24
	row(y, l.Date, r.IssuedAt.UTC().Format(time.DateOnly))
	for _, p := range r.Parts {
		y -= 24
		row(y, fmt.Sprintf("%s %d", l.Instalment, p.Seq), money.XAF(p.Amount).String())
	}
	y -= 24
	row(y, l.Balance, r.BalanceAfter.String())

	const module = 3
	size := code.Size * module
	x0, y0 := 56, y-40-size
	c.WriteString("0 g\n")
	for py := range code.Size {
		for px := range code.Size {
			if code.Black(px, py) {
				fmt.Fprintf(&c, "%d %d %d %d re f\n", x0+px*module, y0+(code.Size-1-py)*module, module, module)
			}
		}
	}
	text(x0+size+20, y0+size-14, 10, false, l.Verify)
	text(x0+size+20, y0+size-30, 8, false, r.VerificationCode)
	return buildPDF(c.Bytes()), nil
}

func buildPDF(content []byte) []byte {
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Contents 6 0 R /Resources << /Font << /F1 4 0 R /F2 5 0 R >> >> >>",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold /Encoding /WinAnsiEncoding >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", len(content), content),
	}
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objects))
	for i, o := range objects {
		offsets[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, o := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xref)
	return b.Bytes()
}

// pdfText escapes a string for a PDF literal, writing accented Latin letters in WinAnsi.
func pdfText(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '(' || r == ')' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r >= 0x20 && r < 0x7f:
			b.WriteRune(r)
		case r >= 0xa0 && r <= 0xff:
			fmt.Fprintf(&b, "\\%03o", r)
		case r == ' ' || r == ' ':
			b.WriteByte(' ')
		default:
			b.WriteByte('?')
		}
	}
	return b.String()
}
