package laravelcsv_test

import (
	stdcsv "encoding/csv"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"os"
	"reflect"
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

func newApp(t *testing.T, routes func(*routing.Router), packages ...laravel.Package) *laraveltest.Client {
	t.Helper()
	return laraveltest.New(t, laravel.Options{
		Packages: packages,
		Routes: laravel.Routes{
			Bare: func(route *routing.Router, _ *config.Config) { routes(route) },
		},
	})
}

func respond(res *web.Response, err error) *web.Response {
	if err != nil {
		return web.Fail(err)
	}
	return res
}

func TestDownloadResponses(t *testing.T) {
	cases := []struct {
		path, contentType, disposition, body string
		handle                               web.Handler
	}{
		{"/download", "text/csv", `attachment; filename="sales.csv"`, "item,price\nTea,2\n",
			func(*web.Request) *web.Response {
				r, err := csv.NewReaderFromString("item,price\nTea,2\n")
				if err != nil {
					return web.Fail(err)
				}
				return respond(laravelcsv.Download("sales.csv", r))
			}},
		{"/inline", "text/csv", "", "Tea,2\n",
			func(*web.Request) *web.Response {
				w := csv.NewBufferWriter()
				if _, err := w.InsertOne([]string{"Tea", "2"}); err != nil {
					return web.Fail(err)
				}
				return respond(laravelcsv.Download("", w))
			}},
		{"/custom", "text/csv; charset=utf-8", "", "Tea,2\n",
			func(*web.Request) *web.Response {
				r, err := csv.NewReaderFromString("Tea,2\n")
				if err != nil {
					return web.Fail(err)
				}
				return respond(laravelcsv.DownloadWithContentType("", "text/csv; charset=utf-8", r))
			}},
		{"/stream", "text/csv; charset=utf-8", `attachment; filename="sales.csv"`,
			"\ufeff\"'=1+1\";\"Tea\"\r\n",
			func(*web.Request) *web.Response {
				return respond(laravelcsv.StreamDownload("sales.csv", func(w *csv.Writer) error {
					_, err := w.InsertOne([]string{"=1+1", "Tea"})
					return err
				}, laravelcsv.WithDelimiter(";"), laravelcsv.WithEnclosure("\""),
					laravelcsv.WithEscape(""), laravelcsv.WithEndOfLine("\r\n"), laravelcsv.WithQuoting(csv.QuotingAll),
					laravelcsv.WithOutputBOM(csv.BOMUTF8), laravelcsv.WithEscapeFormula(csv.EscapeFormula{}),
					laravelcsv.WithFlushThreshold(2), laravelcsv.WithContentType("text/csv; charset=utf-8")))
			}},
	}
	client := newApp(t, func(route *routing.Router) {
		for _, tc := range cases {
			route.Get(tc.path, tc.handle)
		}
	})
	for _, tc := range cases {
		t.Run(tc.path, func(t *testing.T) {
			res := client.Get(tc.path).AssertOK()
			assertResponse(t, res, tc.contentType, tc.disposition, tc.body)
		})
	}
}

func assertResponse(t *testing.T, res *webtest.Response, contentType, disposition, body string) {
	t.Helper()
	if got := res.Header.Values("Content-Type"); len(got) != 1 || got[0] != contentType {
		t.Errorf("Content-Type = %q, want %q", got, contentType)
	}
	if got := res.Header.Get("Content-Disposition"); got != disposition {
		t.Errorf("Content-Disposition = %q, want %q", got, disposition)
	}
	if got := res.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q, want nosniff", got)
	}
	if res.Body != body {
		t.Errorf("body = %q, want %q", res.Body, body)
	}
}

func TestConverterResponses(t *testing.T) {
	const rows = "name\nTea & cake\n"
	const xmlCompact = xml.Header + "<csv><row><cell>Tea &amp; cake</cell></row></csv>\n"
	const xmlIndented = xml.Header + "<csv>\n  <row>\n    <cell>Tea &amp; cake</cell>\n  </row>\n</csv>\n"
	const html = "<table><thead><tr><th scope=\"col\">&lt;Name&gt;</th></tr></thead><tfoot><tr><th scope=\"col\">End</th></tr></tfoot>" +
		"<tbody><tr><td>Tea &amp; cake</td></tr></tbody></table>"
	cases := []struct {
		path, contentType, disposition, body string
		render                               func(*csv.Reader) (*web.Response, error)
	}{
		{"/json", "application/json; charset=utf-8", `attachment; filename="data.json"`, `[{"name":"Tea & cake"}]`,
			func(r *csv.Reader) (*web.Response, error) {
				return laravelcsv.DownloadJSON("data.json", &csv.JsonConverter{}, r)
			}},
		{"/ndjson", "application/x-ndjson; charset=utf-8", `attachment; filename="data.ndjson"`, "{\"name\":\"Tea & cake\"}\n",
			func(r *csv.Reader) (*web.Response, error) {
				c := (csv.JsonConverter{}).Format(csv.JsonFormatNdJson)
				return laravelcsv.DownloadJSON("data.ndjson", &c, r)
			}},
		{"/ndjson-header", "application/x-ndjson; charset=utf-8", "", "[\"food\"]\n[\"Tea & cake\"]\n",
			func(r *csv.Reader) (*web.Response, error) {
				c := (csv.JsonConverter{}).Format(csv.JsonFormatNdJsonHeader)
				header := []string{"food"}
				res, err := laravelcsv.DownloadJSON("", &c, r, header...)
				header[0] = "changed"
				return res, err
			}},
		{"/xml", "application/xml; charset=utf-8", `attachment; filename="data.xml"`, xmlCompact,
			func(r *csv.Reader) (*web.Response, error) {
				return laravelcsv.DownloadXML("data.xml", &csv.XMLConverter{}, r, false)
			}},
		{"/xml-formatted", "application/xml; charset=utf-8", "", xmlIndented,
			func(r *csv.Reader) (*web.Response, error) {
				return laravelcsv.DownloadXML("", &csv.XMLConverter{}, r, true)
			}},
		{"/html", "text/html; charset=utf-8", "", html,
			func(r *csv.Reader) (*web.Response, error) {
				return laravelcsv.HTMLResponse(&csv.HTMLConverter{}, r, []string{"<Name>"}, []string{"End"})
			}},
	}
	client := newApp(t, func(route *routing.Router) {
		for _, tc := range cases {
			route.Get(tc.path, func(*web.Request) *web.Response {
				r, err := csv.NewReaderFromString(rows, csv.WithHeaderOffset(0))
				if err != nil {
					return web.Fail(err)
				}
				return respond(tc.render(r))
			})
		}
	})
	for _, tc := range cases {
		t.Run(tc.path, func(t *testing.T) {
			assertResponse(t, client.Get(tc.path).AssertOK(), tc.contentType, tc.disposition, tc.body)
		})
	}
}

func TestDownloadRejectsInvalidArgumentsBeforeStreaming(t *testing.T) {
	source := csv.NewBufferWriter()
	produce := func(*csv.Writer) error {
		t.Error("called producer for invalid response")
		return nil
	}
	for _, name := range []string{"report\r\nX-Injected: yes", "../report.csv", "dir\\report.csv", "\x00.csv"} {
		res, err := laravelcsv.Download(name, source)
		assertRejected(t, res, err)
		res, err = laravelcsv.StreamDownload(name, produce)
		assertRejected(t, res, err)
		res, err = laravelcsv.DownloadJSON(name, &csv.JsonConverter{}, &csv.Reader{})
		assertRejected(t, res, err)
		res, err = laravelcsv.DownloadXML(name, &csv.XMLConverter{}, &csv.Reader{}, false)
		assertRejected(t, res, err)
	}
	for _, contentType := range []string{"", "invalid-type", "text/csv\r\nX-Injected: yes", "text/csv; p=\"\x01\""} {
		res, err := laravelcsv.DownloadWithContentType("", contentType, source)
		assertRejected(t, res, err)
	}
	for _, opt := range []laravelcsv.StreamOption{
		nil, laravelcsv.WithDelimiter("bad"), laravelcsv.WithEnclosure(""), laravelcsv.WithEscape("bad"),
		laravelcsv.WithEndOfLine(""), laravelcsv.WithQuoting(255), laravelcsv.WithOutputBOM("invalid"),
		laravelcsv.WithFlushThreshold(0), laravelcsv.WithContentType("text/csv\r\nX-Injected: yes"),
	} {
		res, err := laravelcsv.StreamDownload("data.csv", produce, opt)
		assertRejected(t, res, err)
	}
	res, err := laravelcsv.StreamDownload("", nil)
	assertRejected(t, res, err)
	res, err = laravelcsv.Download("", nil)
	assertRejected(t, res, err)
	res, err = laravelcsv.Download("", (*csv.Writer)(nil))
	assertRejected(t, res, err)
	res, err = laravelcsv.HTMLResponse(&csv.HTMLConverter{}, (*csv.Reader)(nil), nil, nil)
	assertRejected(t, res, err)
	res, err = laravelcsv.DownloadXML("", nil, &csv.Reader{}, false)
	assertRejected(t, res, err)
	invalidJSON := (csv.JsonConverter{}).Format(255)
	res, err = laravelcsv.DownloadJSON("", &invalidJSON, &csv.Reader{})
	assertRejected(t, res, err)
	withHeader := (csv.JsonConverter{}).Format(csv.JsonFormatNdJsonHeader)
	res, err = laravelcsv.DownloadJSON("", &withHeader, &csv.Reader{})
	assertRejected(t, res, err)
}

func assertRejected(t *testing.T, res *web.Response, err error) {
	t.Helper()
	if res != nil || !errors.Is(err, csv.ErrInvalidArgument) {
		t.Fatalf("got response %v and error %v, want ErrInvalidArgument and no response", res, err)
	}
}

func TestPackageRegistration(t *testing.T) {
	var retained *laravelcsv.Config
	pkg := laravelcsv.New(func(cfg *laravelcsv.Config) {
		retained = cfg
		cfg.Delimiter = ";"
		cfg.Quoting = csv.QuotingAll
		cfg.EscapeFormulas = true
	})
	route := func(route *routing.Router) {
		route.Get("/", func(r *web.Request) *web.Response {
			copy := laravelcsv.ConfigFrom(r)
			copy.Delimiter = "|"
			if laravelcsv.ConfigFrom(r).Delimiter == copy.Delimiter {
				return web.Fail(errors.New("mutated the application's config"))
			}
			return respond(laravelcsv.From(r).StreamDownload("", func(w *csv.Writer) error {
				_, err := w.InsertOne([]string{"Tea", "=1+1"})
				return err
			}))
		})
	}
	custom := newApp(t, route, pkg)
	retained.Delimiter = ":"
	assertResponse(t, custom.Get("/").AssertOK(), "text/csv", "", "\"Tea\";\"'=1+1\"\n")
	defaults := newApp(t, route)
	assertResponse(t, defaults.Get("/").AssertOK(), "text/csv", "", "Tea,'=1+1\n")
	if got := laravelcsv.ConfigFrom(nil); got != laravelcsv.DefaultConfig() {
		t.Errorf("ConfigFrom(nil) = %+v, want default config", got)
	}

	for _, change := range []func(*laravelcsv.Config){
		func(c *laravelcsv.Config) { c.Delimiter = "bad" },
		func(c *laravelcsv.Config) { c.Enclosure = "'" },
		func(c *laravelcsv.Config) { c.OutputBOM = csv.BOMUTF16LE },
		func(c *laravelcsv.Config) { c.Quoting, c.Escape = csv.QuotingEscapeOnly, "" },
		func(c *laravelcsv.Config) { c.OutputBOM = "bad" },
		func(c *laravelcsv.Config) { c.Limits.MaxInputBytes = -1 },
	} {
		app, err := laravel.New(laravel.Options{
			Env:      config.NewEnv(map[string]string{"APP_ENV": "testing"}),
			Packages: []laravel.Package{laravelcsv.New(change)},
		})
		if app != nil {
			t.Cleanup(func() { _ = app.Close() })
		}
		if !errors.Is(err, csv.ErrInvalidArgument) {
			t.Fatalf("laravel.New error = %v, want ErrInvalidArgument", err)
		}
	}
}

type uploadForm struct {
	File *web.Upload `json:"file"`
}

func TestMultipartUploads(t *testing.T) {
	pkg := laravelcsv.New(func(cfg *laravelcsv.Config) {
		cfg.Delimiter = ";"
		cfg.Limits.MaxInputBytes = 14
	})
	client := newApp(t, func(route *routing.Router) {
		route.Post("/{mode}", func(r *web.Request) *web.Response {
			form, err := r.Bind[uploadForm]()
			if err != nil {
				return web.Fail(err)
			}
			svc := laravelcsv.From(r)
			opts := []csv.ReaderOption{csv.WithHeaderOffset(0)}
			var reader *csv.Reader
			if r.PathValue("mode") == "stream" {
				var closeFile io.Closer
				reader, closeFile, err = svc.StreamFromUpload(form.File, opts...)
				if err == nil {
					defer closeFile.Close()
				}
			} else {
				reader, err = svc.FromUpload(form.File, opts...)
			}
			if errors.Is(err, csv.ErrLimitExceeded) {
				return web.Text("input limit").WithStatus(http.StatusRequestEntityTooLarge)
			}
			if err != nil {
				return web.Fail(err)
			}
			row, err := reader.First()
			if err != nil {
				return web.Fail(err)
			}
			value, _ := row.Field("price")
			_, err = reader.First()
			if r.PathValue("mode") == "stream" {
				if !errors.Is(err, csv.ErrUnavailableStream) {
					return web.Fail(errors.New("stream should be single pass"))
				}
			} else if err != nil {
				return web.Fail(err)
			}
			return web.Text(value)
		})
	}, pkg)
	upload := func(mode, body string) *webtest.Response {
		return client.Upload("/"+mode, nil, webtest.File{Field: "file", Name: "report.csv", Content: []byte(body)})
	}

	upload("buffer", "name;price\na;2").AssertOK().AssertSee("2")
	upload("buffer", "name;price\na;200\n").AssertStatus(http.StatusRequestEntityTooLarge)
	upload("stream", "name;price\na;200\n").AssertOK().AssertSee("200")
}

func TestUploadRejections(t *testing.T) {
	if _, err := laravelcsv.FromUpload(nil); !errors.Is(err, csv.ErrUnavailableStream) {
		t.Fatalf("nil buffered upload: %v", err)
	}
	if _, closer, err := laravelcsv.StreamFromUpload(nil); closer != nil || !errors.Is(err, csv.ErrUnavailableStream) {
		t.Fatalf("nil streaming upload: closer %v, error %v", closer, err)
	}

	client := newApp(t, func(route *routing.Router) {
		route.Post("/", func(r *web.Request) *web.Response {
			form, err := r.Bind[uploadForm]()
			if err != nil {
				return web.Fail(err)
			}
			reader, closer, err := laravelcsv.StreamFromUpload(form.File, csv.WithDelimiter("invalid"))
			if err == nil || reader != nil || closer != nil {
				return web.Fail(errors.New("accepted invalid streaming reader option"))
			}
			path := form.File.Path()
			if err := os.Remove(path); err != nil {
				return web.Fail(err)
			}
			if err := os.Mkdir(path, 0700); err != nil {
				return web.Fail(err)
			}

			_, err = laravelcsv.FromUpload(form.File)
			if !errors.Is(err, csv.ErrUnavailableStream) {
				return web.Fail(errors.New("buffered reader accepted a directory"))
			}
			_, closer, err = laravelcsv.StreamFromUpload(form.File)
			if closer != nil || !errors.Is(err, csv.ErrUnavailableStream) {
				return web.Fail(errors.New("streaming reader accepted a directory"))
			}
			return web.Text("rejected")
		})
	})
	client.Upload("/", nil, webtest.File{
		Field: "file", Name: "report.csv", Content: []byte("name,price\n"),
	}).AssertOK().AssertSee("rejected")
}

func TestStreamRunsAfterHandlerReturns(t *testing.T) {
	var handlerReturned bool
	client := newApp(t, func(route *routing.Router) {
		route.Get("/", func(*web.Request) *web.Response {
			defer func() { handlerReturned = true }()
			return respond(laravelcsv.StreamDownload("", func(w *csv.Writer) error {
				if !handlerReturned {
					return errors.New("producer ran inside the handler")
				}
				_, err := w.InsertOne(strings.Fields("Tea cake"))
				return err
			}))
		})
	})
	assertResponse(t, client.Get("/").AssertOK(), "text/csv", "", "Tea,cake\n")
}

func TestStreamDownloadFormulaEscaping(t *testing.T) {
	stream := func(options ...laravelcsv.StreamOption) web.Handler {
		return func(r *web.Request) *web.Response {
			return respond(laravelcsv.From(r).StreamDownload("", func(w *csv.Writer) error {
				_, err := w.InsertAll([][]string{{"Tea", " =1+1"}, {"safe", " leading text"}})
				return err
			}, options...))
		}
	}
	client := newApp(t, func(route *routing.Router) {
		route.Get("/spreadsheet", stream())
		route.Get("/raw", stream(laravelcsv.WithoutEscapeFormula()))
		route.Get("/league", stream(laravelcsv.WithEscapeFormula(csv.EscapeFormula{})))
	})
	assertResponse(t, client.Get("/spreadsheet").AssertOK(), "text/csv", "", "Tea,\"' =1+1\"\nsafe,\" leading text\"\n")
	for _, path := range []string{"/raw", "/league"} {
		assertResponse(t, client.Get(path).AssertOK(), "text/csv", "", "Tea,\" =1+1\"\nsafe,\" leading text\"\n")
	}
}

func TestProtectedStreamDownloadDialect(t *testing.T) {
	client := newApp(t, func(route *routing.Router) {
		route.Get("/", func(*web.Request) *web.Response {
			return respond(laravelcsv.StreamDownload("", func(w *csv.Writer) error {
				for _, err := range []error{
					w.SetEscape("\\"), w.SetQuoting(csv.QuotingNone), w.SetFormulaGuard(csv.EscapeFormula{}),
					w.SetDelimiter(";"), w.SetEnclosure("'"),
				} {
					if !errors.Is(err, csv.ErrInvalidArgument) {
						return errors.New("producer changed the protected dialect or formula guard")
					}
				}
				w.SetEndOfLine("\n=1+1\n")
				if _, err := w.InsertOne([]string{"safe"}); !errors.Is(err, csv.ErrInvalidArgument) {
					return errors.New("producer wrote a row with an unsafe terminator")
				}
				w.SetEndOfLine("\n")
				w.AddFormatter(func(fields []string) []string {
					fields[1] = "=1+1"
					return fields
				})
				w.AddValidator(func(fields []string) bool {
					guarded := fields[1] == "'=1+1"
					fields[1] = "=2+2"
					return guarded
				}, "guard is applied before validation")
				_, err := w.InsertAll([][]string{
					{"literal \\\",=CMD|example", "replace me", "line one\nline two"},
					{"plain", "replace me", "comma, quote \" and newline\n"},
				})
				return err
			}))
		})
	})
	body := client.Get("/").AssertOK().Body
	got, err := stdcsv.NewReader(strings.NewReader(body)).ReadAll()
	want := [][]string{
		{"literal \\\",=CMD|example", "'=1+1", "line one\nline two"},
		{"plain", "'=1+1", "comma, quote \" and newline\n"},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("read downloaded CSV = %q, %v, want %q (raw %q)", got, err, want, body)
	}
}

func TestProtectedStreamOptions(t *testing.T) {
	produce := func(*csv.Writer) error { return nil }
	cases := []struct {
		name      string
		configure func(*laravelcsv.Config)
		options   []laravelcsv.StreamOption
	}{
		{"escape", func(c *laravelcsv.Config) { c.Escape = "\\" }, []laravelcsv.StreamOption{laravelcsv.WithEscape("\\")}},
		{"unquoted", func(c *laravelcsv.Config) { c.Quoting = csv.QuotingNone }, []laravelcsv.StreamOption{laravelcsv.WithQuoting(csv.QuotingNone)}},
		{"escape only", func(c *laravelcsv.Config) { c.Quoting, c.Escape = csv.QuotingEscapeOnly, "\\" }, []laravelcsv.StreamOption{
			laravelcsv.WithEscape("\\"), laravelcsv.WithQuoting(csv.QuotingEscapeOnly),
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := laravelcsv.DefaultConfig()
			tc.configure(&cfg)
			if err := cfg.Validate(); !errors.Is(err, csv.ErrInvalidArgument) {
				t.Errorf("protected Config.Validate: %v", err)
			}
			cfg.EscapeFormulas = false
			if err := cfg.Validate(); err != nil {
				t.Errorf("unprotected Config.Validate: %v", err)
			}
			if _, err := laravelcsv.StreamDownload("", produce, tc.options...); !errors.Is(err, csv.ErrInvalidArgument) {
				t.Errorf("protected StreamDownload: %v", err)
			}
			options := append(tc.options, laravelcsv.WithoutEscapeFormula())
			if _, err := laravelcsv.StreamDownload("", produce, options...); err != nil {
				t.Errorf("unprotected StreamDownload: %v", err)
			}
		})
	}
	if _, err := laravelcsv.StreamDownload("", produce, laravelcsv.WithQuoting(csv.QuotingEscapeOnly)); !errors.Is(err, csv.ErrInvalidArgument) {
		t.Errorf("protected EscapeOnly without an escape byte: %v", err)
	}
}
