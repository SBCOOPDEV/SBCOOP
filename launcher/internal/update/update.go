// Package update holds the signed update list (manifest.json) of SB COOP:
// format, ed25519 signature, version comparison and verified downloads.
// It is used by the launcher and by the sbcoop-release tool.
package update

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	FormatVersion = 1
	ProjectName   = "SBCOOP"
	MaxFileSize   = 200 << 20 // no SB COOP file is bigger than this
	maxListSize   = 1 << 20
)

// URLs allowed in the manifest (the release files of GitHub).
var allowedURLPrefixes = []string{
	"https://github.com/SBCOOPDEV/SBCOOP/releases/download/",
	"https://github.com/UE4SS-RE/RE-UE4SS/releases/download/",
}

// One downloadable file.
type Component struct {
	Version string `json:"version"`
	URL     string `json:"url"`
	SHA256  string `json:"sha256"`
	Size    int64  `json:"size"`
}

// What one update channel offers.
type Channel struct {
	Launcher    *Component `json:"launcher,omitempty"`
	Mod         *Component `json:"mod,omitempty"`
	UE4SS       *Component `json:"ue4ss,omitempty"`
	MinLauncher string     `json:"minLauncher,omitempty"` // launchers older than this must update first
	Notes       string     `json:"notes,omitempty"`       // patch notes (markdown), used when GitHub is out of reach
	Published   string     `json:"published,omitempty"`
}

type Manifest struct {
	Format   int                 `json:"format"`
	Project  string              `json:"project"`
	Channels map[string]*Channel `json:"channels"`
}

// Channel returns the files of a channel. Beta falls back to stable when no
// beta was published.
func (m *Manifest) Channel(name string) *Channel {
	if name == "beta" {
		if c := m.Channels["beta"]; c != nil {
			return c
		}
	}
	return m.Channels["stable"]
}

func (c *Component) check(what string) error {
	if c == nil {
		return nil
	}
	if !ValidVersion(c.Version) {
		return fmt.Errorf("%s: invalid version %q", what, c.Version)
	}
	ok := false
	for _, p := range allowedURLPrefixes {
		if strings.HasPrefix(c.URL, p) && !strings.ContainsAny(c.URL[len(p):], " \\") {
			ok = true
		}
	}
	if !ok {
		return fmt.Errorf("%s: download address not allowed: %s", what, c.URL)
	}
	if b, err := hex.DecodeString(c.SHA256); err != nil || len(b) != sha256.Size {
		return fmt.Errorf("%s: invalid SHA-256", what)
	}
	if c.Size <= 0 || c.Size > MaxFileSize {
		return fmt.Errorf("%s: invalid size", what)
	}
	return nil
}

// Validate checks the content of a manifest (after its signature).
func (m *Manifest) Validate() error {
	if m.Format != FormatVersion {
		return fmt.Errorf("unsupported update list format %d", m.Format)
	}
	if m.Project != ProjectName {
		return errors.New("this update list is not for SB COOP")
	}
	if m.Channels["stable"] == nil {
		return errors.New("the update list has no stable channel")
	}
	for name, c := range m.Channels {
		if c == nil {
			return fmt.Errorf("empty channel %s", name)
		}
		if name != "stable" && name != "beta" {
			return fmt.Errorf("unknown channel %s", name)
		}
		if c.MinLauncher != "" && !ValidVersion(c.MinLauncher) {
			return fmt.Errorf("%s: invalid minimum launcher version", name)
		}
		for what, comp := range map[string]*Component{"launcher": c.Launcher, "mod": c.Mod, "ue4ss": c.UE4SS} {
			if err := comp.check(name + " " + what); err != nil {
				return err
			}
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// Keys and signatures (ed25519, texts in base64)
// ---------------------------------------------------------------------------

// GenerateKey returns a new key pair: public key and private key (seed).
func GenerateKey() (pub, priv string, err error) {
	p, s, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}
	return base64.StdEncoding.EncodeToString(p), base64.StdEncoding.EncodeToString(s.Seed()), nil
}

func ParsePublicKey(s string) (ed25519.PublicKey, error) {
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil || len(b) != ed25519.PublicKeySize {
		return nil, errors.New("invalid public key")
	}
	return ed25519.PublicKey(b), nil
}

func ParsePrivateKey(s string) (ed25519.PrivateKey, error) {
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil || len(b) != ed25519.SeedSize {
		return nil, errors.New("invalid private key")
	}
	return ed25519.NewKeyFromSeed(b), nil
}

// PublicKeyOf returns the public key matching a private key.
func PublicKeyOf(priv ed25519.PrivateKey) string {
	return base64.StdEncoding.EncodeToString(priv.Public().(ed25519.PublicKey))
}

// Sign returns the signature of data, as the content of manifest.json.sig.
func Sign(data []byte, priv ed25519.PrivateKey) string {
	return base64.StdEncoding.EncodeToString(ed25519.Sign(priv, data)) + "\n"
}

// Verify checks the signature, then parses and validates the manifest.
func Verify(data, sig []byte, pub ed25519.PublicKey) (*Manifest, error) {
	if len(pub) != ed25519.PublicKeySize {
		return nil, errors.New("no update key in this launcher")
	}
	s, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(sig)))
	if err != nil || len(s) != ed25519.SignatureSize {
		return nil, errors.New("the signature file is damaged")
	}
	if !ed25519.Verify(pub, data, s) {
		return nil, errors.New("the update list signature is wrong: nothing was installed")
	}
	var m Manifest // unknown fields are allowed: newer lists stay readable
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("the update list cannot be read: %v", err)
	}
	if err := m.Validate(); err != nil {
		return nil, err
	}
	return &m, nil
}

// ---------------------------------------------------------------------------
// Versions: "1.2.3" or "1.2.3-beta.1" (a pre-release comes before the release)
// ---------------------------------------------------------------------------

type version struct {
	nums [3]int
	pre  string
}

func parseVersion(s string) (version, bool) {
	var v version
	s = strings.TrimPrefix(strings.TrimSpace(s), "v")
	core, pre, _ := strings.Cut(s, "-")
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return v, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 || n > 99999 || (len(p) > 1 && p[0] == '0') {
			return v, false
		}
		v.nums[i] = n
	}
	if strings.Contains(s, "-") && (pre == "" || strings.ContainsAny(pre, " +")) {
		return v, false
	}
	v.pre = pre
	return v, true
}

func ValidVersion(s string) bool { _, ok := parseVersion(s); return ok }

// Compare returns -1, 0 or 1. Invalid versions are older than valid ones.
func Compare(a, b string) int {
	va, oka := parseVersion(a)
	vb, okb := parseVersion(b)
	switch {
	case !oka && !okb:
		return 0
	case !oka:
		return -1
	case !okb:
		return 1
	}
	for i := 0; i < 3; i++ {
		if va.nums[i] != vb.nums[i] {
			if va.nums[i] < vb.nums[i] {
				return -1
			}
			return 1
		}
	}
	switch {
	case va.pre == vb.pre:
		return 0
	case va.pre == "":
		return 1
	case vb.pre == "":
		return -1
	}
	return comparePre(va.pre, vb.pre)
}

// Pre-release parts: numbers compare as numbers, words as text.
func comparePre(a, b string) int {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(pa) && i < len(pb); i++ {
		na, ea := strconv.Atoi(pa[i])
		nb, eb := strconv.Atoi(pb[i])
		switch {
		case ea == nil && eb == nil:
			if na != nb {
				if na < nb {
					return -1
				}
				return 1
			}
		case ea == nil:
			return -1
		case eb == nil:
			return 1
		case pa[i] != pb[i]:
			if pa[i] < pb[i] {
				return -1
			}
			return 1
		}
	}
	switch {
	case len(pa) < len(pb):
		return -1
	case len(pa) > len(pb):
		return 1
	}
	return 0
}

// ---------------------------------------------------------------------------
// Files
// ---------------------------------------------------------------------------

// FileSHA256 returns the SHA-256 (hex) and size of a file.
func FileSHA256(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// Client is the HTTP client used for downloads.
var Client = &http.Client{Timeout: 5 * time.Minute}

// UserAgent is sent with every request (GitHub asks for one).
var UserAgent = "SBCOOP-Launcher"

// Get downloads a small file (update list, signature), limited in size.
func Get(url string, limit int64) ([]byte, error) {
	if limit <= 0 {
		limit = maxListSize
	}
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", UserAgent)
	resp, err := Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: HTTP %d", url, resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("%s: file too big", url)
	}
	return b, nil
}

// Download saves a component to dest after checking its size and SHA-256.
// Nothing is left at dest when a check fails.
func Download(c *Component, dest string) error {
	req, err := http.NewRequest("GET", c.URL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", UserAgent)
	resp, err := Client.Do(req)
	if err != nil {
		return fmt.Errorf("download failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download failed: HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength > 0 && resp.ContentLength != c.Size {
		return fmt.Errorf("download failed: size %d, expected %d", resp.ContentLength, c.Size)
	}
	return saveChecked(resp.Body, c, dest)
}

func saveChecked(r io.Reader, c *Component, dest string) error {
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	tmp := dest + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(r, c.Size+1))
	cerr := f.Close()
	if err == nil {
		err = cerr
	}
	if err == nil && n != c.Size {
		err = fmt.Errorf("wrong size: %d bytes, expected %d", n, c.Size)
	}
	if err == nil && !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), c.SHA256) {
		err = errors.New("the file is damaged or was changed (SHA-256 does not match): nothing was installed")
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	os.Remove(dest)
	return os.Rename(tmp, dest)
}
