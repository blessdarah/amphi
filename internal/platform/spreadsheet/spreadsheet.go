// Package spreadsheet reads the uploads used to load an institution quickly during set-up
// (US-M01-06, US-M03-02): a CSV (UTF-8, comma or semicolon) or the first sheet of an XLSX
// becomes a header row and data rows that keep their spreadsheet row numbers, so every
// error can point at the row the user sees in Excel. It also holds the import report
// shared by every import use case.
package spreadsheet

import (
	"bytes"
	"encoding/csv"
	"errors"
	"io"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"

	"unisys/internal/platform/apperr"
)

const (
	MaxBytes = 2 << 20 // 2 MB
	MaxRows  = 2000    // data rows, the header excluded
)

// ---------- errors ----------

var (
	ErrTooLarge          = apperr.Invalid("import.file_too_large", map[string]any{"maxBytes": MaxBytes})
	ErrTooManyRows       = apperr.Invalid("import.too_many_rows", map[string]any{"maxRows": MaxRows})
	ErrUnsupportedFormat = apperr.Invalid("import.unsupported_format", map[string]any{"formats": "csv, xlsx"})
	ErrNotUTF8           = apperr.Invalid("import.not_utf8", nil)
	ErrEmpty             = apperr.Invalid("import.empty", nil)
)

// Row-level codes, shared by every import.
const (
	CodeInvalidRows   apperr.Code = "import.invalid_rows"   // the whole file: some rows failed, nothing saved
	CodeDuplicateCode apperr.Code = "import.duplicate_code" // the same code twice in the file
	CodeRequired      apperr.Code = "import.required"       // an empty cell in a required column
	CodeNotANumber    apperr.Code = "import.not_a_number"   // a whole number was expected
	CodeInvalidValue  apperr.Code = "import.invalid_value"  // a domain rule refused the value (params: field, rule)
)

// ErrorCodes are the i18n keys this package can return (checked at start-up).
var ErrorCodes = []string{"import.file_too_large", "import.too_many_rows", "import.unsupported_format",
	"import.not_utf8", "import.empty", "import.unreadable", "import.missing_columns", "import.duplicate_column",
	string(CodeInvalidRows), string(CodeDuplicateCode), string(CodeRequired), string(CodeNotANumber), string(CodeInvalidValue)}

func unreadable(reason string) error {
	return apperr.Invalid("import.unreadable", map[string]any{"reason": reason})
}

// ---------- reading ----------

// Row is one data row. Number is the spreadsheet row number (the header is row 1).
type Row struct {
	Number int
	cells  map[string]string
}

// Get returns the trimmed cell under the normalised column name, or "".
func (r Row) Get(column string) string { return r.cells[column] }

type Sheet struct {
	Headers []string // normalised, in file order
	Rows    []Row    // fully empty rows are skipped
}

// Has reports whether the file has the column.
func (s Sheet) Has(column string) bool { return slices.Contains(s.Headers, column) }

// Require fails with import.missing_columns listing every required column the header lacks.
func (s Sheet) Require(columns ...string) error {
	var missing []string
	for _, c := range columns {
		if !s.Has(c) {
			missing = append(missing, c)
		}
	}
	if len(missing) > 0 {
		return apperr.Invalid("import.missing_columns", map[string]any{"columns": missing})
	}
	return nil
}

var (
	zipMagic = []byte("PK\x03\x04")
	oleMagic = []byte{0xD0, 0xCF, 0x11, 0xE0} // legacy .xls
)

// Read parses an upload. The format comes from the content, not the file name: an XLSX is
// a zip, a legacy .xls is refused, anything else is read as CSV.
func Read(r io.Reader) (Sheet, error) {
	b, err := io.ReadAll(io.LimitReader(r, MaxBytes+1))
	if err != nil {
		return Sheet{}, unreadable(err.Error())
	}
	if len(b) > MaxBytes {
		return Sheet{}, ErrTooLarge
	}
	var records [][]string
	switch {
	case bytes.HasPrefix(b, zipMagic):
		records, err = readXLSX(b)
	case bytes.HasPrefix(b, oleMagic):
		return Sheet{}, ErrUnsupportedFormat
	default:
		records, err = readCSV(b)
	}
	if err != nil {
		return Sheet{}, err
	}
	return build(records)
}

func readCSV(b []byte) ([][]string, error) {
	b = bytes.TrimPrefix(b, []byte("\xEF\xBB\xBF"))
	if !utf8.Valid(b) {
		return nil, ErrNotUTF8
	}
	cr := csv.NewReader(bytes.NewReader(b))
	cr.Comma = delimiter(b)
	cr.FieldsPerRecord = -1 // rows may be shorter or longer than the header
	var out records
	for {
		// encoding/csv drops empty lines; put them back so record i stays spreadsheet row i+1.
		for rest := b[cr.InputOffset():]; ; {
			if rest = bytes.TrimPrefix(rest, []byte("\r")); !bytes.HasPrefix(rest, []byte("\n")) {
				break
			}
			rest = rest[1:]
			if err := out.add(nil); err != nil {
				return nil, err
			}
		}
		rec, err := cr.Read()
		if err == io.EOF {
			return out.list, nil
		}
		if err != nil {
			return nil, unreadable(err.Error())
		}
		if err := out.add(rec); err != nil {
			return nil, err
		}
	}
}

// delimiter picks ';' when the header line has more semicolons than commas: French-locale
// Excel saves "CSV" with semicolons because the comma is the decimal separator.
func delimiter(b []byte) rune {
	line, _, _ := bytes.Cut(b, []byte("\n"))
	if bytes.Count(line, []byte(";")) > bytes.Count(line, []byte(",")) {
		return ';'
	}
	return ','
}

func readXLSX(b []byte) ([][]string, error) {
	// Size limits guard against zip bombs: the upload is at most 2 MB compressed.
	f, err := excelize.OpenReader(bytes.NewReader(b), excelize.Options{UnzipSizeLimit: 64 << 20, UnzipXMLSizeLimit: 32 << 20})
	if err != nil {
		return nil, unreadable(err.Error())
	}
	defer func() { _ = f.Close() }()
	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return nil, ErrEmpty
	}
	rows, err := f.Rows(sheets[0])
	if err != nil {
		return nil, unreadable(err.Error())
	}
	defer func() { _ = rows.Close() }()
	var out records
	for rows.Next() {
		rec, err := rows.Columns()
		if err != nil {
			return nil, unreadable(err.Error())
		}
		if err := out.add(rec); err != nil {
			return nil, err
		}
	}
	if err := rows.Error(); err != nil {
		return nil, unreadable(err.Error())
	}
	return out.list, nil
}

// records stops reading as soon as the file has more than MaxRows non-empty data rows,
// so a huge file is refused without being held in memory.
type records struct {
	list   [][]string
	filled int // non-empty records, the header included
}

func (r *records) add(rec []string) error {
	r.list = append(r.list, rec)
	if !blank(rec) {
		if r.filled++; r.filled > MaxRows+1 {
			return ErrTooManyRows
		}
	}
	return nil
}

// build turns records (record i is spreadsheet row i+1) into a Sheet. The header is the
// first non-empty row; in practice that is row 1.
func build(records [][]string) (Sheet, error) {
	h := 0
	for h < len(records) && blank(records[h]) {
		h++
	}
	if h == len(records) {
		return Sheet{}, ErrEmpty
	}
	var s Sheet
	cols := make([]string, len(records[h]))
	for i, c := range records[h] {
		c = NormaliseHeader(c)
		if c != "" && s.Has(c) {
			return Sheet{}, apperr.Invalid("import.duplicate_column", map[string]any{"column": c})
		}
		cols[i] = c
		if c != "" {
			s.Headers = append(s.Headers, c)
		}
	}
	for i := h + 1; i < len(records); i++ {
		if blank(records[i]) {
			continue
		}
		if len(s.Rows) == MaxRows {
			return Sheet{}, ErrTooManyRows
		}
		row := Row{Number: i + 1, cells: make(map[string]string, len(cols))}
		for j, v := range records[i] {
			if j < len(cols) && cols[j] != "" {
				row.cells[cols[j]] = strings.TrimSpace(v)
			}
		}
		s.Rows = append(s.Rows, row)
	}
	if len(s.Rows) == 0 {
		return Sheet{}, ErrEmpty
	}
	return s, nil
}

// NormaliseHeader turns " Name-EN " into "name_en".
func NormaliseHeader(h string) string {
	h = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, "\uFEFF")))
	return strings.NewReplacer(" ", "_", "-", "_").Replace(h)
}

func blank(rec []string) bool {
	for _, v := range rec {
		if strings.TrimSpace(v) != "" {
			return false
		}
	}
	return true
}

// ---------- report ----------

// Report is the outcome of an import. When Errors is not empty nothing was saved.
type Report struct {
	Rows    int        // data rows read
	Created []Item     // empty on a dry run or when any row failed
	Errors  []RowError // ordered by row
}

// Item is one created record.
type Item struct {
	Row  int
	ID   uuid.UUID
	Code string
}

// RowError is one problem in one row. Column is "" when it concerns the whole row.
type RowError struct {
	Row    int
	Column string
	Code   apperr.Code
	Params map[string]any
}

// Errors collects row errors in the order rows are checked.
type Errors []RowError

func (e *Errors) Add(row int, column string, code apperr.Code, params map[string]any) {
	*e = append(*e, RowError{Row: row, Column: column, Code: code, Params: params})
}

// AddErr records what a domain constructor refused. A request.invalid error becomes
// import.invalid_value and its field param is mapped to a column by columns (fields not
// in the map fall back to column); any other 4xx error keeps its code and points at column.
// Anything else (a database failure) is returned for the caller to abort with.
func (e *Errors) AddErr(row int, column string, columns map[string]string, err error) error {
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Status < 400 || ae.Status >= 500 {
		return err
	}
	code := ae.Code
	if code == apperr.CodeBadRequest {
		code = CodeInvalidValue
		if f, ok := ae.Params["field"].(string); ok && columns[f] != "" {
			column = columns[f]
		}
	}
	e.Add(row, column, code, ae.Params)
	return nil
}

// Sorted returns the errors ordered by row, keeping the order within a row.
func (e Errors) Sorted() []RowError {
	out := slices.Clone(e)
	slices.SortStableFunc(out, func(a, b RowError) int { return a.Row - b.Row })
	return out
}

// Codes tracks codes seen in a file, to report duplicates against their first row.
type Codes map[string]int

// Seen reports the row that first used code, recording row when it is new. Empty codes
// are never duplicates (they fail validation instead).
func (c Codes) Seen(code string, row int) (first int, dup bool) {
	if code == "" {
		return 0, false
	}
	if first, ok := c[code]; ok {
		return first, true
	}
	c[code] = row
	return 0, false
}

// List returns the codes seen, for one lookup query.
func (c Codes) List() []string {
	out := make([]string, 0, len(c))
	for k := range c {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// AuditReason is the audit reason for every record an import creates.
func AuditReason(filename string) string {
	if i := strings.LastIndexAny(filename, `/\`); i >= 0 {
		filename = filename[i+1:]
	}
	if filename = strings.TrimSpace(filename); filename == "" {
		filename = "upload"
	}
	filename = strings.ToValidUTF8(filename, "")
	if r := []rune(filename); len(r) > 200 {
		filename = string(r[:200])
	}
	return "import: " + filename
}
