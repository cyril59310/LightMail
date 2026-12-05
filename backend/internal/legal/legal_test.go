package legal

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func render(t *testing.T, info Info, name, target, acceptLang string) (int, http.Header, string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, target, nil)
	if acceptLang != "" {
		req.Header.Set("Accept-Language", acceptLang)
	}
	rec := httptest.NewRecorder()
	Handler(info, name).ServeHTTP(rec, req)
	return rec.Code, rec.Header(), rec.Body.String()
}

func TestPages(t *testing.T) {
	u, _ := url.Parse("https://mail.example.com")
	info := Info{AppName: "LightMail", PublicURL: u, Operator: "Jean <Dupont>", Contact: "privacy@example.com", Jurisdiction: "France"}

	for _, tc := range []struct{ name, target, accept, lang, want string }{
		{"privacy", "/privacy", "fr-FR,fr;q=0.9", "fr", "Politique de confidentialité"},
		{"privacy", "/privacy", "de-DE, en;q=0.5", "en", "Limited Use requirements"},
		{"privacy", "/privacy?lang=fr", "en-US", "fr", "exigences d’utilisation limitée"},
		{"privacy", "/privacy", "", "en", "Privacy Policy"},
		{"terms", "/terms?lang=en", "", "en", "Terms of Use"},
		{"terms", "/terms", "fr", "fr", "Conditions d’utilisation"},
		{"about", "/about", "fr", "fr", "Se connecter"},
		{"about", "/about?lang=en", "", "en", "mail.google.com"},
	} {
		code, h, body := render(t, info, tc.name, tc.target, tc.accept)
		if code != http.StatusOK {
			t.Fatalf("%s: status %d", tc.target, code)
		}
		if h.Get("Content-Language") != tc.lang {
			t.Errorf("%s (%q): language %q, want %q", tc.target, tc.accept, h.Get("Content-Language"), tc.lang)
		}
		for _, want := range []string{tc.want, "mail.example.com", `href="mailto:privacy@example.com"`, "Jean &lt;Dupont&gt;"} {
			if !strings.Contains(body, want) {
				t.Errorf("%s (%s): missing %q", tc.target, tc.lang, want)
			}
		}
		if strings.Contains(body, "<script") || strings.Contains(body, "Jean <Dupont>") {
			t.Errorf("%s: unexpected script or unescaped operator", tc.target)
		}
	}
}

func TestDefaultsWithoutOperator(t *testing.T) {
	u, _ := url.Parse("https://mail.example.com")
	_, _, body := render(t, Info{AppName: "LightMail", PublicURL: u}, "privacy", "/privacy?lang=en", "")
	if !strings.Contains(body, "the administrator of this instance") || strings.Contains(body, "mailto:") {
		t.Error("expected the generic operator wording and no mailto link")
	}
	_, _, body = render(t, Info{AppName: "LightMail", PublicURL: u}, "terms", "/terms?lang=fr", "")
	if !strings.Contains(body, "droit du pays où l’Exploitant est établi") {
		t.Error("expected the generic governing law wording")
	}
}
