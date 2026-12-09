package testdata

import (
	"embed"
	"fmt"
	"io/fs"
	"strings"
)

//go:embed data
var files embed.FS

func Get(name string) ([]byte, error) {
	return files.ReadFile("data/" + name)
}

func MustGet(name string) []byte {
	b, err := Get(name)
	if err != nil {
		panic(fmt.Sprintf("testdata: %v", err))
	}
	return b
}

func List(prefix string) []string {
	var out []string
	fs.WalkDir(files, "data", func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasPrefix(strings.TrimPrefix(path, "data/"), prefix) {
			out = append(out, strings.TrimPrefix(path, "data/"))
		}
		return nil
	})
	return out
}
