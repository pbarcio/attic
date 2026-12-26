// Package backup keeps an encrypted copy of files somewhere else, for the day this server is gone.
//
// What lies there: files cut into pieces, each piece once, however often it occurs; and for every day a list of what there was, and of
// which pieces. All of it is encrypted here, with the recovery key, before it goes out. Whoever keeps it sees how many pieces there are,
// how large they are and when they came, and can delete them. They can't read anything, and what they change is noticed.
//
//	attic-backup.json   what this is, and whether a key is the right one
//	data/ab/abcd…       a piece; the name is an HMAC of what is in it
//	days/2026…          one for each time it ran
package backup

import (
	"bytes"
	"compress/flate"
	"context"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strings"
	"time"

	"golang.org/x/crypto/chacha20poly1305"
)

// Place is where it goes. Names are always the ones from above, never something people have written.
type Place interface {
	Put(ctx context.Context, name string, b []byte) error
	Get(ctx context.Context, name string) ([]byte, error) // fs.ErrNotExist: it isn't there
	List(ctx context.Context, dir string, each func(name string, size int64, at time.Time)) error
	Delete(ctx context.Context, name string) error
	Close()
}

var (
	ErrKey     = errors.New("that isn't the recovery key of this backup")
	ErrDamaged = errors.New("the backup is damaged")
	ErrOther   = errors.New("there is a backup already")
	ErrNewer   = errors.New("the backup is from a newer Attic")
)

const (
	about   = "attic-backup.json"
	format  = 1
	pieceIs = 4 << 20
	idSize  = 20
)

type id [idSize]byte

func (i id) String() string { return hex.EncodeToString(i[:]) }
func (i id) file() string   { s := i.String(); return "data/" + s[:2] + "/" + s }

func parseID(s string) (i id, err error) {
	b, err := hex.DecodeString(s)
	if err != nil || len(b) != idSize {
		return i, ErrDamaged
	}
	copy(i[:], b)
	return i, nil
}

// Box is an open backup.
type Box struct {
	place Place
	names []byte // for the names of the pieces
	seal  cipher.AEAD
	id    string
}

const letters = "abcdefghjkmnpqrstuvwxyz23456789" // nothing that looks like something else

// NewKey makes a recovery key: about 158 bits, so nobody has to choose a good password.
func NewKey() string {
	var b strings.Builder
	for i := 0; i < 32; {
		var x [1]byte
		rand.Read(x[:])
		if int(x[0]) >= 256/len(letters)*len(letters) {
			continue
		}
		if i > 0 && i%4 == 0 {
			b.WriteByte('-')
		}
		b.WriteByte(letters[int(x[0])%len(letters)])
		i++
	}
	return b.String()
}

// Plain is a key as it counts, however it was typed.
func Plain(key string) string {
	return strings.Map(func(r rune) rune {
		if strings.ContainsRune(letters, r) {
			return r
		}
		return -1
	}, strings.ToLower(key))
}

type card struct {
	What    string    `json:"what"`
	Format  int       `json:"format"`
	ID      string    `json:"id"`
	Check   string    `json:"check"`
	Created time.Time `json:"created"`
}

func open(p Place, key, id string) (*Box, string, error) {
	part := func(what string) []byte {
		b, err := hkdf.Key(sha256.New, []byte(Plain(key)), []byte(id), "attic backup 1: "+what, 32)
		if err != nil {
			panic(err) // only for lengths that make no sense
		}
		return b
	}
	seal, err := chacha20poly1305.NewX(part("pieces"))
	return &Box{place: p, names: part("names"), seal: seal, id: id}, hex.EncodeToString(part("check")), err
}

// Create begins a backup in an empty place.
func Create(ctx context.Context, p Place, key string, now time.Time) (*Box, error) {
	if len(Plain(key)) < 32 {
		return nil, ErrKey
	}
	if _, err := p.Get(ctx, about); err == nil {
		return nil, ErrOther
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var b [16]byte
	rand.Read(b[:])
	box, check, err := open(p, key, hex.EncodeToString(b[:]))
	if err != nil {
		return nil, err
	}
	c, _ := json.MarshalIndent(card{"A backup by Attic, encrypted", format, box.id, check, now.UTC().Truncate(time.Second)}, "", "  ")
	return box, p.Put(ctx, about, append(c, '\n'))
}

// Open goes on with a backup, or reads one. fs.ErrNotExist: there is none.
func Open(ctx context.Context, p Place, key string) (*Box, error) {
	b, err := p.Get(ctx, about)
	if err != nil {
		return nil, err
	}
	var c card
	if json.Unmarshal(b, &c) != nil || c.ID == "" {
		return nil, ErrDamaged
	}
	if c.Format > format {
		return nil, ErrNewer
	}
	box, check, err := open(p, key, c.ID)
	if err == nil && !hmac.Equal([]byte(check), []byte(c.Check)) {
		return nil, ErrKey
	}
	return box, err
}

// Close ends the connection.
func (b *Box) Close() { b.place.Close() }

// ID is what this backup is called.
func (b *Box) ID() string { return b.id }

// name is what a piece is called: the same for the same content, and it tells nobody else anything.
func (b *Box) name(plain []byte) (i id) {
	h := hmac.New(sha256.New, b.names)
	h.Write(plain)
	copy(i[:], h.Sum(nil))
	return i
}

// lock packs and encrypts something. It is tied to its name: nobody can put one piece in the place of another.
func (b *Box) lock(name string, plain []byte) []byte {
	body, how := plain, byte(0)
	if small := pack(plain); small != nil {
		body, how = small, 1
	}
	n := b.seal.NonceSize()
	out := make([]byte, 1+n, 1+n+1+len(body)+b.seal.Overhead())
	out[0] = format
	rand.Read(out[1 : 1+n])
	in := out[1+n : 1+n+1+len(body)]
	in[0] = how
	copy(in[1:], body)
	return b.seal.Seal(out, out[1:1+n], in, []byte(name))
}

func (b *Box) unlock(name string, sealed []byte) ([]byte, error) {
	n := b.seal.NonceSize()
	if len(sealed) < 1+n+1 || sealed[0] != format {
		return nil, ErrDamaged
	}
	out, err := b.seal.Open(sealed[1+n:1+n], sealed[1:1+n], sealed[1+n:], []byte(name))
	if err != nil || len(out) == 0 {
		return nil, ErrDamaged
	}
	if out[0] == 0 {
		return out[1:], nil
	}
	r := flate.NewReader(bytes.NewReader(out[1:]))
	plain, err := io.ReadAll(io.LimitReader(r, pieceIs+1))
	if err != nil || len(plain) > pieceIs {
		return nil, ErrDamaged
	}
	return plain, nil
}

// pack makes something smaller, or says nil if that isn't worth it. A look at the beginning is enough to know: photos and films don't get any smaller.
func pack(b []byte) []byte {
	try := func(b []byte) []byte {
		var out bytes.Buffer
		out.Grow(len(b) / 2)
		w, _ := flate.NewWriter(&out, flate.BestSpeed)
		w.Write(b)
		w.Close()
		return out.Bytes()
	}
	if len(b) < 64 {
		return nil
	}
	head := b[:min(len(b), 32<<10)]
	small := try(head)
	if len(small) > len(head)*9/10 {
		return nil
	}
	if len(head) < len(b) {
		if small = try(b); len(small) > len(b)*9/10 {
			return nil
		}
	}
	return small
}

// fetch gets a piece and looks whether it is the one it should be.
func (b *Box) fetch(ctx context.Context, i id) ([]byte, error) {
	sealed, err := again(ctx, func() ([]byte, error) { return b.place.Get(ctx, i.file()) })
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%w: a piece is missing", ErrDamaged)
	} else if err != nil {
		return nil, err
	}
	plain, err := b.unlock(i.file(), sealed)
	if err != nil {
		return nil, err
	}
	if b.name(plain) != i {
		return nil, ErrDamaged
	}
	return plain, nil
}

// waits are how long to wait before something is tried once more. Tests make them short.
var waits = []time.Duration{2 * time.Second, 10 * time.Second, 60 * time.Second}

// Final is for what won't get better by trying again: a wrong password, a full disk.
type Final struct{ Err error }

func (f Final) Error() string { return f.Err.Error() }
func (f Final) Unwrap() error { return f.Err }

func again[T any](ctx context.Context, f func() (T, error)) (out T, err error) {
	for n := 0; ; n++ {
		out, err = f()
		if err == nil || errors.Is(err, fs.ErrNotExist) || errors.As(err, new(Final)) || n == len(waits) || ctx.Err() != nil {
			return out, err
		}
		select {
		case <-ctx.Done():
			return out, ctx.Err()
		case <-time.After(waits[n]):
		}
	}
}
