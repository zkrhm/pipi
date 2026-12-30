package ws

import "testing"

func TestImageName(t *testing.T) {
	for dest, want := range map[string]string{
		"img/a.png":        "a.png",
		"./img/a.png":      "a.png",
		"img/my%20pic.png": "my pic.png",
		"img/A.JPG":        "A.JPG",
		"img/a.exe":        "",
		"img/sub/a.png":    "",
		"img/.hid.png":     "",
		"img/%2e%2e.png":   "",
		"img/a%2Fb.png":    "",
		"img/":             "",
		"https://x/a.png":  "",
		"img/%zz.png":      "",
	} {
		got, ok := ImageName(dest)
		if got != want || ok != (want != "") {
			t.Errorf("ImageName(%q) = %q, %v; want %q", dest, got, ok, want)
		}
	}
}
