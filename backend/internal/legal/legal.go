// Package legal serves the instance’s public pages: home page (/about),
// privacy policy (/privacy) and terms of use (/terms). They are rendered on
// the server, without JavaScript, so that
// they can be read by anyone (including the Google and Microsoft app
// verification teams) without signing in. French and English are available:
// ?lang= wins, then Accept-Language, then English.
package legal

import (
	"bytes"
	"embed"
	"html/template"
	"net/http"
	"net/url"
	"strings"
)

//go:embed templates/*.html
var files embed.FS

// Updated is the date of the last change to the texts, shown on both pages.
// Change it whenever the templates change in substance.
var Updated = map[string]string{"fr": "5 décembre 2026", "en": "5 December 2026"}

// Info describes who runs the instance. Empty fields fall back to a generic
// wording ("the administrator of this instance").
type Info struct {
	AppName      string
	PublicURL    *url.URL
	Operator     string // person or organisation running the instance
	Contact      string // email address for privacy requests
	Jurisdiction string // governing law, e.g. "France"
}

type page struct {
	Info
	Lang, Other, OtherName, Path, Updated, Host, Title string
	ContactURL                                         template.URL
}

var titles = map[string]string{
	"about.fr": "À propos", "about.en": "About",
	"privacy.fr": "Politique de confidentialité", "privacy.en": "Privacy Policy",
	"terms.fr": "Conditions d’utilisation", "terms.en": "Terms of Use",
}

var tpl = template.Must(template.ParseFS(files, "templates/*.html"))

// Handler returns the handler for one page ("about", "privacy" or "terms").
func Handler(info Info, name string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		lang := pickLang(r)
		p := page{Info: info, Lang: lang, Path: "/" + name, Updated: Updated[lang], Host: info.PublicURL.Host, Title: titles[name+"."+lang]}
		if lang == "fr" {
			p.Other, p.OtherName = "en", "English"
		} else {
			p.Other, p.OtherName = "fr", "Français"
		}
		if info.Contact != "" {
			p.ContactURL = template.URL("mailto:" + url.PathEscape(info.Contact))
		}
		var buf bytes.Buffer
		if err := tpl.ExecuteTemplate(&buf, name+"."+lang+".html", p); err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		h := w.Header()
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("Content-Language", lang)
		h.Set("Cache-Control", "public, max-age=3600")
		h.Set("Vary", "Accept-Language")
		_, _ = w.Write(buf.Bytes())
	}
}

func pickLang(r *http.Request) string {
	switch q := r.URL.Query().Get("lang"); q {
	case "fr", "en":
		return q
	}
	for _, part := range strings.Split(r.Header.Get("Accept-Language"), ",") {
		tag := strings.ToLower(strings.TrimSpace(strings.SplitN(part, ";", 2)[0]))
		switch {
		case tag == "fr" || strings.HasPrefix(tag, "fr-"):
			return "fr"
		case tag == "en" || strings.HasPrefix(tag, "en-"):
			return "en"
		}
	}
	return "en"
}
