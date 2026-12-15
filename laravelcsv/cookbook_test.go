package laravelcsv_test

import (
	"net/http"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/web"
	"go.laravel.com/webtest"

	"github.com/bowerbird-si/laravel-go-csv"
	"github.com/bowerbird-si/laravel-go-csv/laravelcsv"
)

type invoiceRow struct {
	Number string `csv:"number"`
	Total  int    `csv:"total"`
}

func parseUploadedInvoices(upload *web.Upload) ([]invoiceRow, error) {
	limits := csv.DefaultLimits()
	limits.MaxFieldBytes = 64 * 1024
	limits.MaxRecordBytes = 256 * 1024

	reader, closer, err := laravelcsv.StreamFromUpload(upload,
		csv.WithHeaderOffset(0),
		csv.WithEscape(""),
		csv.WithLimits(limits),
	)
	if err != nil {
		return nil, err
	}
	defer closer.Close()

	var rows []invoiceRow
	for row, err := range csv.DecodeRecords[invoiceRow](reader) {
		if err != nil {
			return nil, err
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func exportMembersCSV(members [][]string) (*web.Response, error) {
	return laravelcsv.StreamDownload(
		"members-2026.csv",
		func(w *csv.Writer) error {
			if _, err := w.InsertOne([]string{"name", "note"}); err != nil {
				return err
			}
			_, err := w.InsertAll(members)
			return err
		},
		laravelcsv.WithOutputBOM(csv.BOMUTF8),
		laravelcsv.WithEndOfLine("\r\n"),
		laravelcsv.WithContentType("text/csv; charset=utf-8"),
	)
}

type invoiceUploadForm struct {
	Sheet *web.Upload `json:"sheet"`
}

func TestCookbookLaravelRecipes(t *testing.T) {
	t.Parallel()

	var imported []invoiceRow
	app := laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{
			laravelcsv.New(),
		},
		Routes: laravel.Routes{
			Bare: func(route *routing.Router, _ *config.Config) {
				route.Post("/invoices", func(r *web.Request) *web.Response {
					form, err := r.Bind[invoiceUploadForm]()
					if err != nil {
						return web.Text(err.Error()).WithStatus(http.StatusBadRequest)
					}
					rows, err := parseUploadedInvoices(form.Sheet)
					if err != nil {
						return web.Text(err.Error()).WithStatus(http.StatusUnprocessableEntity)
					}
					imported = rows
					return web.Text("ok")
				})
				route.Get("/members.csv", func(*web.Request) *web.Response {
					res, err := exportMembersCSV([][]string{
						{"Jane Van Placeholder", "=SUM(A1:A2)"},
					})
					if err != nil {
						return web.Text(err.Error()).WithStatus(http.StatusInternalServerError)
					}
					return res
				})
			},
		},
	})

	app.Upload("/invoices", nil, webtest.File{
		Field:   "sheet",
		Name:    "invoices.csv",
		Content: []byte("number,total\nINV-001,150\nINV-002,240\n"),
	}).AssertStatus(http.StatusOK)

	if len(imported) != 2 || imported[0].Number != "INV-001" || imported[1].Total != 240 {
		t.Fatalf("unexpected imported invoices: %#v", imported)
	}

	res := app.Get("/members.csv")
	res.AssertStatus(http.StatusOK)
	if got := res.Header.Get("Content-Type"); got != "text/csv; charset=utf-8" {
		t.Fatalf("Content-Type = %q", got)
	}
	if got := res.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q", got)
	}
	body := res.Body
	if !strings.HasPrefix(body, string(csv.BOMUTF8)) {
		t.Fatalf("expected UTF-8 BOM prefix, got %q", body)
	}
	if !strings.Contains(body, "'=SUM(A1:A2)\r\n") {
		t.Fatalf("expected escaped formula with CRLF, got %q", body)
	}
}
