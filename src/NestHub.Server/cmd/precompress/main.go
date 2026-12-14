// Command precompress builds smaller HTTP representations alongside web assets.
package main

import (
	"bytes"
	"compress/gzip"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/andybalholm/brotli"
	"golang.org/x/sync/errgroup"
)

func main() {
	if len(os.Args) != 2 {
		log.Fatal("usage: precompress <wwwroot>")
	}
	var jobs errgroup.Group
	jobs.SetLimit(min(8, runtime.GOMAXPROCS(0)))
	walkErr := filepath.WalkDir(os.Args[1], func(name string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		switch strings.ToLower(filepath.Ext(name)) {
		case ".js", ".css", ".html", ".svg", ".json", ".webmanifest":
			jobs.Go(func() error { return compressFile(name) })
		}
		return nil
	})
	if err := errors.Join(walkErr, jobs.Wait()); err != nil {
		log.Fatal(err)
	}
}

// Refresh both variants so repeated builds cannot serve obsolete content.
func compressFile(name string) error {
	data, err := os.ReadFile(name)
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	if len(data) > 1024 {
		br := brotli.NewWriterLevel(&buf, 6)
		if _, err := br.Write(data); err != nil {
			return err
		}
		if err := br.Close(); err != nil {
			return err
		}
	}
	if err := saveVariant(name+".br", buf.Bytes(), len(data)); err != nil {
		return err
	}
	buf.Reset()
	if len(data) > 1024 {
		gz, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
		if err != nil {
			return err
		}
		if _, err := gz.Write(data); err != nil {
			return err
		}
		if err := gz.Close(); err != nil {
			return err
		}
	}
	return saveVariant(name+".gz", buf.Bytes(), len(data))
}

func saveVariant(name string, data []byte, originalSize int) error {
	if len(data) > 0 && len(data) < originalSize {
		return os.WriteFile(name, data, 0644)
	}
	if err := os.Remove(name); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
