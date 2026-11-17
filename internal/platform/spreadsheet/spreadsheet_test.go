package spreadsheet

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"

	"unisys/internal/platform/apperr"
)

func code(err error) apperr.Code {
	var e *apperr.Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

func TestCSVComma(t *testing.T) {
	in := "Code, Name EN ,name-fr\nSC,Faculty of Science,\"Faculté des Sciences, Ngoa\"\n\n , ,\nFA,Arts,Arts\n"
	s, err := Read(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(s.Headers, []string{"code", "name_en", "name_fr"}) {
		t.Fatalf("headers %v", s.Headers)
	}
	if len(s.Rows) != 2 || s.Rows[0].Number != 2 || s.Rows[1].Number != 5 {
		t.Fatalf("rows %+v", s.Rows)
	}
	if s.Rows[0].Get("name_fr") != "Faculté des Sciences, Ngoa" || s.Rows[1].Get("code") != "FA" || s.Rows[1].Get("missing") != "" {
		t.Fatalf("cells %+v", s.Rows)
	}
}

func TestCSVSemicolonWithBOM(t *testing.T) {
	in := "\xEF\xBB\xBFcode;name_en;name_fr;credits\r\nCSC301;Data Structures;Structures de données;6\r\n"
	s, err := Read(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if s.Headers[0] != "code" || len(s.Rows) != 1 || s.Rows[0].Get("name_fr") != "Structures de données" || s.Rows[0].Get("credits") != "6" {
		t.Fatalf("%+v", s)
	}
}

func TestXLSX(t *testing.T) {
	f := excelize.NewFile()
	sh := f.GetSheetName(0)
	_ = f.SetSheetRow(sh, "A1", &[]any{"Code", "Title EN", "Credits"})
	_ = f.SetSheetRow(sh, "A2", &[]any{"CSC301", "Data Structures", 6})
	// row 3 left empty
	_ = f.SetSheetRow(sh, "A4", &[]any{"CSC302", " Compilers ", 5})
	_, _ = f.NewSheet("Ignored")
	_ = f.SetSheetRow("Ignored", "A1", &[]any{"other"})
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		t.Fatal(err)
	}
	s, err := Read(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(s.Headers, []string{"code", "title_en", "credits"}) || len(s.Rows) != 2 {
		t.Fatalf("%+v", s)
	}
	if r := s.Rows[1]; r.Number != 4 || r.Get("title_en") != "Compilers" || r.Get("credits") != "5" {
		t.Fatalf("row %+v", r)
	}
}

func TestLimitsAndBadFiles(t *testing.T) {
	var b strings.Builder
	b.WriteString("code\n")
	for i := range MaxRows {
		fmt.Fprintf(&b, "C%d\n", i)
	}
	if s, err := Read(strings.NewReader(b.String())); err != nil || len(s.Rows) != MaxRows {
		t.Fatalf("exactly the limit: %v", err)
	}
	b.WriteString("\n\nlast\n")
	if _, err := Read(strings.NewReader(b.String())); code(err) != "import.too_many_rows" {
		t.Fatalf("one row too many: %v", err)
	}
	if _, err := Read(strings.NewReader(strings.Repeat("x", MaxBytes+1))); code(err) != "import.file_too_large" {
		t.Fatalf("too large: %v", err)
	}
	for name, in := range map[string]string{
		"import.empty":              "\n\n",
		"import.not_utf8":           "code\nd\xe9partement\n",
		"import.unsupported_format": "\xD0\xCF\x11\xE0rest of an old xls",
		"import.unreadable":         "PK\x03\x04not really a zip",
		"import.duplicate_column":   "code,Code\nA,B\n",
	} {
		if _, err := Read(strings.NewReader(in)); code(err) != apperr.Code(name) {
			t.Errorf("%s: got %v", name, err)
		}
	}
	if _, err := Read(strings.NewReader("code\n")); code(err) != "import.empty" {
		t.Errorf("header only: %v", err)
	}
}

func TestRequire(t *testing.T) {
	s, _ := Read(strings.NewReader("code,name_en\nA,B\n"))
	err := s.Require("code", "name_en", "name_fr", "type")
	var e *apperr.Error
	if !errors.As(err, &e) || e.Code != "import.missing_columns" || !slices.Equal(e.Params["columns"].([]string), []string{"name_fr", "type"}) {
		t.Fatalf("%v", err)
	}
	if err := s.Require("code"); err != nil {
		t.Fatal(err)
	}
}

func TestErrorsAndCodes(t *testing.T) {
	var e Errors
	if err := e.AddErr(3, "code", map[string]string{"nameEn": "name_en"},
		apperr.Invalid(apperr.CodeBadRequest, map[string]any{"field": "nameEn", "rule": "1-200 characters"})); err != nil {
		t.Fatal(err)
	}
	_ = e.AddErr(2, "code", nil, apperr.Invalid("orgunit.invalid_code", nil))
	if boom := errors.New("db down"); e.AddErr(2, "", nil, boom) != boom {
		t.Fatal("non-domain errors are returned")
	}
	got := e.Sorted()
	if len(got) != 2 || got[0].Row != 2 || got[1].Code != CodeInvalidValue || got[1].Column != "name_en" {
		t.Fatalf("%+v", got)
	}
	c := Codes{}
	if _, dup := c.Seen("A", 2); dup {
		t.Fatal("first use")
	}
	if first, dup := c.Seen("A", 5); !dup || first != 2 {
		t.Fatal("duplicate")
	}
	if AuditReason(`C:\Users\me\Faculties.xlsx`) != "import: Faculties.xlsx" {
		t.Fatal(AuditReason(`C:\Users\me\Faculties.xlsx`))
	}
}
