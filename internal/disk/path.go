// Package disk is the only part of Attic that touches people's files. Everything goes through an os.Root, which the
// system itself keeps inside its folder, and every name is checked before it gets that far.
package disk

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// Hidden is the folder in every space that belongs to Attic: trash, old versions, unfinished uploads.
const Hidden = ".attic"

var (
	ErrName   = errors.New("name")                      // not a name a file can have
	ErrExists = errors.New("exists")                    // there is something of that name
	ErrInside = errors.New("inside")                    // a folder can't go into itself
	ErrFolder = fmt.Errorf("folder: %w", fs.ErrInvalid) // it was asked for as a file
)

// Clean checks a path that came from outside and gives it back without slashes at the ends. "" is the top of the space.
// It refuses instead of repairing: a path with ".." in it is nobody's honest mistake.
func Clean(p string) (string, error) {
	p = strings.Trim(p, "/")
	if p == "" {
		return "", nil
	}
	if len(p) > 4000 {
		return "", ErrName
	}
	for i, part := range strings.Split(p, "/") {
		if err := checkName(part); err != nil {
			return "", err
		}
		if i == 0 && strings.EqualFold(part, Hidden) {
			return "", ErrName
		}
	}
	return p, nil
}

// Name checks the name of something new. Letters with accents are stored the short way, as Linux and Windows do it;
// a Mac sends the long way, and the same name would be there twice.
func Name(n string) (string, error) {
	n = norm.NFC.String(strings.TrimSpace(n))
	if err := checkName(n); err != nil {
		return "", err
	}
	if strings.EqualFold(n, Hidden) {
		return "", ErrName
	}
	return n, nil
}

// Good says whether a name is one a file here could have.
func Good(n string) bool { return checkName(n) == nil }

func checkName(n string) error {
	if n == "" || n == "." || n == ".." || len(n) > 255 || !utf8.ValidString(n) || strings.ContainsAny(n, "/\\") {
		return ErrName
	}
	for _, r := range n {
		// control characters, and the ones that turn the reading direction around ("exe.jpg" that is a "gpj.exe")
		if unicode.IsControl(r) || (r >= 0x202A && r <= 0x202E) || (r >= 0x2066 && r <= 0x2069) {
			return ErrName
		}
	}
	return nil
}

// Join puts a name into a folder ("" is the top).
func Join(dir, name string) string {
	if dir == "" {
		return name
	}
	return dir + "/" + name
}

// Dir is the folder of a path, "" for the top.
func Dir(p string) string {
	if d := path.Dir(p); d != "." && d != "/" {
		return d
	}
	return ""
}

// Within says whether p is dir or lies somewhere in it.
func Within(p, dir string) bool { return dir == "" || p == dir || strings.HasPrefix(p, dir+"/") }

// split parts a name from its ending: "plan.tar.gz" -> "plan", ".tar.gz"; ".env" has no ending.
func split(name string) (string, string) {
	ext := path.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	if stem == "" {
		return name, ""
	}
	if strings.EqualFold(path.Ext(stem), ".tar") && len(stem) > 4 {
		ext = path.Ext(stem) + ext
		stem = stem[:len(stem)-4]
	}
	return stem, ext
}
