package admin

import (
	"bytes"
	"encoding/base64"
	"encoding/csv"
	"io"
	"net/http"
	"strconv"
	"strings"

	"unisys/internal/lifecycle/admission"
	"unisys/internal/platform/spreadsheet"
	"unisys/web"
)

// Score import (/admin/admissions/{intake}/scores): a CSV or XLSX of application numbers and
// scores, checked first (a dry run with every row's error), then imported, all rows or none. The
// file travels between the two steps in the form, like the structure import.

type scoresPage struct {
	In      admission.IntakeView
	Columns []string
	File    string
	Data    string
	Report  *spreadsheet.Report
	Issues  []importIssue
	Alert   string
}

func (h *handlers) scoresPage(w http.ResponseWriter, r *http.Request) {
	in, ok := h.intakeOf(w, r)
	if !ok {
		return
	}
	v := web.NewView(r, "web.admissions.scores.title")
	if !h.d.Admissions.CanVet(r.Context()) {
		h.locked(w, r, v)
		return
	}
	web.Render(w, r, http.StatusOK, v, scoresView(v, h.studentsShell(r, v, "queue"), scoresPage{In: in, Columns: admission.ScoreColumns}))
}

// scoresUpload is both steps: do=check runs the dry run, do=import saves.
func (h *handlers) scoresUpload(w http.ResponseWriter, r *http.Request) {
	in, ok := h.intakeOf(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	v := web.NewView(r, "web.admissions.scores.title")
	r.Body = http.MaxBytesReader(w, r.Body, 3*spreadsheet.MaxBytes)
	if err := r.ParseMultipartForm(spreadsheet.MaxBytes); err != nil && err != http.ErrNotMultipart {
		_ = r.ParseForm()
	}
	p := scoresPage{In: in, Columns: admission.ScoreColumns, File: r.FormValue("name")}
	var data []byte
	if file, hdr, err := r.FormFile("file"); err == nil {
		defer func() { _ = file.Close() }()
		data, err = io.ReadAll(io.LimitReader(file, spreadsheet.MaxBytes+1))
		if err != nil {
			p.Alert = message(v.Locale, err)
		}
		p.File = hdr.Filename
	} else if d, err := base64.StdEncoding.DecodeString(r.FormValue("data")); err == nil && len(d) > 0 {
		data = d
	}
	path := intakePath(in.ID, "/scores")
	w.Header().Set("HX-Replace-Url", path)
	if len(data) == 0 {
		if p.Alert == "" {
			p.Alert = v.T("web.structure.import.pick_file")
		}
		web.Render(w, r, http.StatusUnprocessableEntity, v, scoresView(v, h.studentsShell(r, v, "queue"), p))
		return
	}
	dry := r.FormValue("do") != "import"
	rep, err := h.d.Admissions.ImportScores(ctx, in.ID, p.File, bytes.NewReader(data), dry)
	if err != nil && errCode(err) != string(spreadsheet.CodeInvalidRows) {
		if denied(err) {
			h.admProblem(w, r, err)
			return
		}
		p.Alert = message(v.Locale, err)
		web.Render(w, r, http.StatusUnprocessableEntity, v, scoresView(v, h.studentsShell(r, v, "queue"), p))
		return
	}
	if !dry && len(rep.Errors) == 0 {
		redirect(w, r, intakePath(in.ID, "/queue?done=scores&n=", strconv.Itoa(len(rep.Created))))
		return
	}
	p.Report, p.Data = &rep, base64.StdEncoding.EncodeToString(data)
	p.Issues = issues(v, data, p.Columns, rep.Errors)
	status := http.StatusOK
	if len(rep.Errors) > 0 {
		status = http.StatusUnprocessableEntity
	}
	web.Render(w, r, status, v, scoresView(v, h.studentsShell(r, v, "queue"), p))
}

// scoresTemplate is the CSV with the header row and one example row per application of the
// intake still to score (at most 50), so the officer fills in the scores.
func (h *handlers) scoresTemplate(w http.ResponseWriter, r *http.Request) {
	in, ok := h.intakeOf(w, r)
	if !ok {
		return
	}
	var b strings.Builder
	cw := csv.NewWriter(&b)
	_ = cw.Write(admission.ScoreColumns)
	apps, _, err := h.d.Admissions.Queue(r.Context(), admission.QueueFilter{IntakeID: in.ID,
		Statuses: []admission.Status{admission.StatusInVetting, admission.StatusNeedsInfo}}, 50)
	if err == nil && len(apps) > 0 {
		for _, a := range apps {
			_ = cw.Write([]string{a.Number, "", ""})
		}
	} else {
		_ = cw.Write([]string{"APP-2026-00001", "72.5", "Interview 14/20"})
	}
	cw.Flush()
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="scores-`+strings.ToLower(in.Code)+`.csv"`)
	_, _ = w.Write([]byte(b.String()))
}
