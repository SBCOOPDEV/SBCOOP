package update

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testManifest() *Manifest {
	return &Manifest{Format: 1, Project: "SBCOOP", Channels: map[string]*Channel{
		"stable": {
			Mod:         &Component{Version: "0.8.0", URL: "https://github.com/SBCOOPDEV/SBCOOP/releases/download/v0.8.0/mod.zip", SHA256: strings.Repeat("ab", 32), Size: 1234},
			UE4SS:       &Component{Version: "4.0.0", URL: "https://github.com/UE4SS-RE/RE-UE4SS/releases/download/v4.0.0/UE4SS_v4.0.0.zip", SHA256: strings.Repeat("cd", 32), Size: 8758673},
			MinLauncher: "0.4.0",
		},
		"beta": {Mod: &Component{Version: "0.9.0-beta.1", URL: "https://github.com/SBCOOPDEV/SBCOOP/releases/download/v0.9.0-beta.1/mod.zip", SHA256: strings.Repeat("ef", 32), Size: 99}},
	}}
}

func signed(t *testing.T, m *Manifest) (data []byte, sig string, pubKey string) {
	t.Helper()
	pub, priv, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	k, _ := ParsePrivateKey(priv)
	data, _ = json.MarshalIndent(m, "", "  ")
	if PublicKeyOf(k) != pub {
		t.Fatal("public key of the private key")
	}
	return data, Sign(data, k), pub
}

func TestVerifyGoodSignature(t *testing.T) {
	data, sig, pub := signed(t, testManifest())
	k, _ := ParsePublicKey(pub)
	m, err := Verify(data, []byte(sig), k)
	if err != nil {
		t.Fatal(err)
	}
	if m.Channel("stable").Mod.Version != "0.8.0" || m.Channel("beta").Mod.Version != "0.9.0-beta.1" {
		t.Fatalf("channels: %+v", m)
	}
	delete(m.Channels, "beta")
	if m.Channel("beta").Mod.Version != "0.8.0" {
		t.Fatal("beta must fall back to stable")
	}
}

func TestVerifyWrongKeyTamperedAndDamaged(t *testing.T) {
	data, sig, _ := signed(t, testManifest())
	otherPub, _, _ := GenerateKey()
	ko, _ := ParsePublicKey(otherPub)
	if _, err := Verify(data, []byte(sig), ko); err == nil || !strings.Contains(err.Error(), "signature is wrong") {
		t.Fatalf("other key: %v", err)
	}
	data2, sig2, pub2 := signed(t, testManifest())
	k2, _ := ParsePublicKey(pub2)
	tampered := []byte(strings.Replace(string(data2), "0.8.0", "0.8.1", 1))
	if _, err := Verify(tampered, []byte(sig2), k2); err == nil {
		t.Fatal("tampered manifest accepted")
	}
	for _, bad := range []string{"", "not base64!", "AAAA"} {
		if _, err := Verify(data2, []byte(bad), k2); err == nil || !strings.Contains(err.Error(), "damaged") {
			t.Fatalf("damaged signature %q: %v", bad, err)
		}
	}
	if _, err := Verify(data2, []byte(sig2), nil); err == nil {
		t.Fatal("no key: accepted")
	}
	if _, err := ParsePublicKey("abc"); err == nil {
		t.Fatal("bad public key accepted")
	}
	if _, err := ParsePrivateKey("AAAA"); err == nil {
		t.Fatal("short private key accepted")
	}
}

func TestValidateRejects(t *testing.T) {
	cases := map[string]func(m *Manifest){
		"format":    func(m *Manifest) { m.Format = 2 },
		"project":   func(m *Manifest) { m.Project = "OTHER" },
		"no stable": func(m *Manifest) { delete(m.Channels, "stable") },
		"channel":   func(m *Manifest) { m.Channels["nightly"] = m.Channels["beta"] },
		"url host":  func(m *Manifest) { m.Channels["stable"].Mod.URL = "https://evil.example/mod.zip" },
		"http": func(m *Manifest) {
			m.Channels["stable"].Mod.URL = "http://github.com/SBCOOPDEV/SBCOOP/releases/download/v1/m.zip"
		},
		"sha":     func(m *Manifest) { m.Channels["stable"].Mod.SHA256 = "1234" },
		"size":    func(m *Manifest) { m.Channels["stable"].Mod.Size = 0 },
		"big":     func(m *Manifest) { m.Channels["stable"].Mod.Size = MaxFileSize + 1 },
		"version": func(m *Manifest) { m.Channels["stable"].Mod.Version = "eight" },
		"min":     func(m *Manifest) { m.Channels["stable"].MinLauncher = "x" },
	}
	for name, change := range cases {
		m := testManifest()
		change(m)
		data, sig, pub := signed(t, m)
		k, _ := ParsePublicKey(pub)
		if _, err := Verify(data, []byte(sig), k); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"0.8.0", "0.7.0", 1}, {"0.7.0", "0.8.0", -1}, {"1.0.0", "1.0.0", 0}, {"v0.8.0", "0.8.0", 0},
		{"0.10.0", "0.9.9", 1}, {"0.9.0-beta.1", "0.9.0", -1}, {"0.9.0", "0.9.0-beta.1", 1},
		{"0.9.0-beta.2", "0.9.0-beta.10", -1}, {"0.9.0-beta", "0.9.0-beta.1", -1}, {"0.9.0-alpha", "0.9.0-beta", -1},
		{"0.9.0-1", "0.9.0-beta", -1}, {"bad", "0.1.0", -1}, {"0.1.0", "bad", 1}, {"bad", "worse", 0},
	}
	for _, c := range cases {
		if got := Compare(c.a, c.b); got != c.want {
			t.Errorf("Compare(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
	for _, v := range []string{"1.2", "1.2.3.4", "01.2.3", "1.2.3-", "1.2.x", "", "1.2.3-a b"} {
		if ValidVersion(v) {
			t.Errorf("%q accepted", v)
		}
	}
}

func TestDownloadChecksSizeAndSHA(t *testing.T) {
	body := []byte("SB COOP file content")
	sum := sha256.Sum256(body)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" {
			http.Error(w, "no user agent", 403)
			return
		}
		switch r.URL.Path {
		case "/ok":
			w.Write(body)
		case "/missing":
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	d := t.TempDir()
	dest := filepath.Join(d, "f.zip")
	good := &Component{Version: "1.0.0", URL: srv.URL + "/ok", SHA256: hex.EncodeToString(sum[:]), Size: int64(len(body))}
	if err := Download(good, dest); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(dest); string(b) != string(body) {
		t.Fatal("content")
	}
	for name, c := range map[string]*Component{
		"sha":     {Version: "1.0.0", URL: srv.URL + "/ok", SHA256: strings.Repeat("00", 32), Size: int64(len(body))},
		"size":    {Version: "1.0.0", URL: srv.URL + "/ok", SHA256: good.SHA256, Size: 5},
		"missing": {Version: "1.0.0", URL: srv.URL + "/missing", SHA256: good.SHA256, Size: int64(len(body))},
	} {
		out := filepath.Join(d, name+".zip")
		if err := Download(c, out); err == nil {
			t.Errorf("%s: accepted", name)
		}
		if _, err := os.Stat(out); !os.IsNotExist(err) {
			t.Errorf("%s: file left behind", name)
		}
		if _, err := os.Stat(out + ".part"); !os.IsNotExist(err) {
			t.Errorf("%s: partial file left behind", name)
		}
	}
	if _, err := Get(srv.URL+"/ok", 4); err == nil {
		t.Fatal("Get over its limit accepted")
	}
	if b, err := Get(srv.URL+"/ok", 0); err != nil || string(b) != string(body) {
		t.Fatalf("Get: %q %v", b, err)
	}
}
