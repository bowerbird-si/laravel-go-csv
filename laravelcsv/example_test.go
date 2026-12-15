package laravelcsv_test

import (
	laravel "go.laravel.com"
	"go.laravel.com/web"

	"github.com/bowerbird-si/laravel-go-csv"
	"github.com/bowerbird-si/laravel-go-csv/laravelcsv"
)

func ExampleNew() {
	options := laravel.Options{
		Packages: []laravel.Package{
			laravelcsv.New(func(cfg *laravelcsv.Config) {
				cfg.Limits.MaxInputBytes = 8 << 20
			}),
		},
	}
	_ = options // Pass to laravel.Run or laravel.New.
}

func ExampleDownload() {
	handler := func(r *web.Request) *web.Response {
		reader, err := csv.NewReaderFromString("name,price\nTea,2\n")
		if err != nil {
			return web.Fail(err)
		}
		response, err := laravelcsv.From(r).Download("prices.csv", reader)
		if err != nil {
			return web.Fail(err)
		}
		return response
	}
	_ = handler // Register on a Laravel router.
}

func ExampleStreamDownload() {
	handler := func(r *web.Request) *web.Response {
		response, err := laravelcsv.From(r).StreamDownload("prices.csv", func(w *csv.Writer) error {
			for _, row := range [][]string{{"name", "price"}, {"Tea", " =1+1"}} {
				if _, err := w.InsertOne(row); err != nil {
					return err
				}
			}
			return nil
		}, laravelcsv.WithOutputBOM(csv.BOMUTF8))
		if err != nil {
			return web.Fail(err)
		}
		return response
	}
	_ = handler // Register on a Laravel router.
}

func ExampleWithoutEscapeFormula() {
	handler := func(r *web.Request) *web.Response {
		response, err := laravelcsv.From(r).StreamDownload("raw.csv", func(w *csv.Writer) error {
			_, err := w.InsertOne([]string{"Tea", " =1+1"})
			return err
		}, laravelcsv.WithoutEscapeFormula())
		if err != nil {
			return web.Fail(err)
		}
		return response
	}
	_ = handler // Register on a Laravel router.
}

func ExampleFromUpload() {
	handler := func(r *web.Request) *web.Response {
		var form struct {
			File *web.Upload `json:"file"`
		}
		if err := r.BindInto(&form); err != nil {
			return web.Fail(err)
		}
		reader, err := laravelcsv.From(r).FromUpload(form.File, csv.WithHeaderOffset(0))
		if err != nil {
			return web.Fail(err)
		}
		header, err := reader.Header()
		if err != nil {
			return web.Fail(err)
		}
		return web.JSON(header)
	}
	_ = handler // Register on a Laravel router.
}
