package render

import (
	"bytes"
	"regexp"
	"strings"
	"testing"
)

const d2Sample = `direction: right
silver_shared -> gold_kinerja: dim
silver_kinerja -> gold_kinerja: fact
`

func TestD2SVGDeterministic(t *testing.T) {
	a, err := d2SVG(d2Sample, d2Light, "light")
	if err != nil {
		t.Fatal(err)
	}
	b, err := d2SVG(d2Sample, d2Light, "light")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a, b) {
		t.Fatal("same source rendered twice gave different SVG")
	}
	s := string(a)
	if !strings.HasPrefix(strings.TrimSpace(s), "<svg") {
		t.Fatalf("want inline <svg> without an XML prolog, got %.40q", s)
	}
	for _, label := range []string{"silver_shared", "gold_kinerja", "dim", "fact"} {
		if !strings.Contains(s, label) {
			t.Errorf("SVG lacks label %q", label)
		}
	}
}

// The light and dark SVGs share one HTML document, so their d2 class hashes
// must differ or one diagram's <style> would restyle the other.
func TestD2LightDarkHashesDiffer(t *testing.T) {
	hash := regexp.MustCompile(`d2-\d+`)
	l, err := d2SVG(d2Sample, d2Light, "light")
	if err != nil {
		t.Fatal(err)
	}
	d, err := d2SVG(d2Sample, d2Dark, "dark")
	if err != nil {
		t.Fatal(err)
	}
	hl, hd := hash.FindString(string(l)), hash.FindString(string(d))
	if hl == "" || hd == "" || hl == hd {
		t.Fatalf("class hashes light %q dark %q: want two different non-empty hashes", hl, hd)
	}
}
