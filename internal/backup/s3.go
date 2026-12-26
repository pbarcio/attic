package backup

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/md5"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// bucket is a place at a cloud that speaks S3: Backblaze B2, Cloudflare R2, Wasabi, Amazon, MinIO and many more. Only the five things a
// backup needs are here, so that no library of thousands of files has to be.
type bucket struct {
	at          *url.URL // https://host/bucket/folder
	key, secret string
	mu          sync.Mutex
	region      string
	c           *http.Client
}

var (
	ErrBucket = errors.New("there is no such bucket")
	ErrDenied = errors.New("the key isn't taken, or may not do that")
)

// S3 is a bucket. endpoint: such as https://s3.us-west-004.backblazeb2.com; region "": found out.
func S3(endpoint, region, name, dir, key, secret string) (Place, error) {
	u, err := url.Parse(strings.TrimRight(endpoint, "/"))
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.RawQuery != "" || u.Path != "" {
		return nil, Final{errors.New("that isn't an address")}
	}
	if region == "" {
		region = regionOf(u.Hostname())
	}
	u = under(u, name+"/"+dir)
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.ResponseHeaderTimeout, tr.MaxIdleConnsPerHost = 2*time.Minute, atOnce
	return &bucket{at: u, key: key, secret: secret, region: region, c: &http.Client{Transport: tr, Timeout: 15 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

var hostRegion = regexp.MustCompile(`(?:^|[.-])([a-z]{2}(?:-[a-z]+)+-\d{1,3})\.`)

func regionOf(host string) string {
	if strings.HasSuffix(host, ".r2.cloudflarestorage.com") {
		return "auto"
	}
	if m := hostRegion.FindStringSubmatch(host + "."); m != nil {
		return m[1]
	}
	return "us-east-1"
}

func (b *bucket) Close() { b.c.CloseIdleConnections() }

type trouble struct {
	Code, Message, Region string
	status                int
}

func (t trouble) Error() string { return fmt.Sprintf("%d %s: %s", t.status, t.Code, t.Message) }

func (b *bucket) ask(ctx context.Context, method, name string, q url.Values, body []byte) (*http.Response, error) {
	for try := 0; ; try++ {
		u := *b.at
		if name != "" {
			u = *b.at.JoinPath(name)
		} else { // the bucket itself, without the folder in it
			u.Path = "/" + strings.SplitN(strings.TrimPrefix(b.at.Path, "/"), "/", 2)[0]
		}
		u.RawPath, u.RawQuery = strict(u.Path), strings.ReplaceAll(q.Encode(), "+", "%20")
		r, err := http.NewRequestWithContext(ctx, method, u.String(), bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		if method == "PUT" {
			sum := md5.Sum(body) // some want it, for buckets nothing can be deleted from
			r.Header.Set("Content-MD5", base64.StdEncoding.EncodeToString(sum[:]))
			r.Header.Set("Content-Type", "application/octet-stream")
		}
		b.mu.Lock()
		region := b.region
		b.mu.Unlock()
		sign(r, body, region, b.key, b.secret, time.Now())
		res, err := b.c.Do(r)
		if err != nil {
			return nil, err
		}
		if res.StatusCode < 300 {
			return res, nil
		}
		t := trouble{status: res.StatusCode}
		some, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
		res.Body.Close()
		xml.Unmarshal(some, &t)
		if t.Region == "" {
			t.Region = res.Header.Get("X-Amz-Bucket-Region")
		}
		if t.Region != "" && t.Region != region && try == 0 { // it says where it is itself
			b.mu.Lock()
			b.region = t.Region
			b.mu.Unlock()
			continue
		}
		switch {
		case t.Code == "NoSuchBucket":
			return nil, Final{errors.Join(ErrBucket, t)}
		case res.StatusCode == 404:
			return nil, fmt.Errorf("%w: %w", fs.ErrNotExist, t)
		case res.StatusCode == 401, res.StatusCode == 403 && t.Code != "RequestTimeTooSkewed":
			return nil, Final{errors.Join(ErrDenied, t)}
		case res.StatusCode >= 400 && res.StatusCode < 500 && res.StatusCode != 408 && res.StatusCode != 429:
			return nil, Final{t}
		}
		return nil, t
	}
}

// strict writes a path the way it is signed: everything but letters, digits and -_.~ as %XX. Go itself leaves a few more signs as they are.
func strict(p string) string {
	var b strings.Builder
	for i := range len(p) {
		if c := p[i]; c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("-_.~/", c) >= 0 {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func (b *bucket) Put(ctx context.Context, name string, body []byte) error {
	res, err := b.ask(ctx, "PUT", name, nil, body)
	if err == nil {
		res.Body.Close()
	}
	return err
}

func (b *bucket) Get(ctx context.Context, name string) ([]byte, error) {
	res, err := b.ask(ctx, "GET", name, nil, nil)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	return io.ReadAll(io.LimitReader(res.Body, largest))
}

func (b *bucket) List(ctx context.Context, dir string, each func(string, int64, time.Time)) error {
	_, folder, _ := strings.Cut(strings.TrimPrefix(b.at.Path, "/"), "/")
	if folder != "" {
		folder += "/"
	}
	q := url.Values{"list-type": {"2"}, "prefix": {folder + dir + "/"}}
	for {
		res, err := b.ask(ctx, "GET", "", q, nil)
		if err != nil {
			return err
		}
		var l struct {
			Contents []struct {
				Key          string
				Size         int64
				LastModified time.Time
			}
			IsTruncated           bool
			NextContinuationToken string
		}
		err = xml.NewDecoder(io.LimitReader(res.Body, largest)).Decode(&l)
		res.Body.Close()
		if err != nil {
			return err
		}
		for _, x := range l.Contents {
			if n, ok := strings.CutPrefix(x.Key, folder); ok {
				each(n, x.Size, x.LastModified)
			}
		}
		if !l.IsTruncated || l.NextContinuationToken == "" {
			return nil
		}
		q.Set("continuation-token", l.NextContinuationToken)
	}
}

func (b *bucket) Delete(ctx context.Context, name string) error {
	res, err := b.ask(ctx, "DELETE", name, nil, nil)
	if err == nil {
		res.Body.Close()
	}
	return err
}

// sign is Amazon's way to say who is asking (Signature Version 4), without sending the secret.
func sign(r *http.Request, body []byte, region, key, secret string, now time.Time) {
	hash := func(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }
	mac := func(k []byte, s string) []byte { h := hmac.New(sha256.New, k); h.Write([]byte(s)); return h.Sum(nil) }
	at, day, sum := now.UTC().Format("20060102T150405Z"), now.UTC().Format("20060102"), hash(body)
	r.Header.Set("X-Amz-Date", at)
	r.Header.Set("X-Amz-Content-Sha256", sum)
	names := []string{"host"}
	for n := range r.Header {
		names = append(names, strings.ToLower(n))
	}
	slices.Sort(names)
	var heads strings.Builder
	for _, n := range names {
		v := r.URL.Host
		if n != "host" {
			v = strings.TrimSpace(r.Header.Get(n))
		}
		heads.WriteString(n + ":" + v + "\n")
	}
	signed, scope := strings.Join(names, ";"), day+"/"+region+"/s3/aws4_request"
	asked := strings.Join([]string{r.Method, r.URL.EscapedPath(), r.URL.RawQuery, heads.String(), signed, sum}, "\n")
	k := mac(mac(mac(mac([]byte("AWS4"+secret), day), region), "s3"), "aws4_request")
	r.Header.Set("Authorization", "AWS4-HMAC-SHA256 Credential="+key+"/"+scope+", SignedHeaders="+signed+", Signature="+hex.EncodeToString(mac(k, "AWS4-HMAC-SHA256\n"+at+"\n"+scope+"\n"+hash([]byte(asked)))))
}
