package handler

import (
	"net/http"
	"testing"
)

func newCatalog() *CatalogHandler {
	return NewCatalogHandler(func(locale string) []map[string]any {
		return []map[string]any{{"type_code": "test", "locale": locale}}
	})
}

// TC-A1-01: List → 401 when tenantID is missing.
func TestCatalogList_MissingTenant(t *testing.T) {
	c, w := buildCtx(http.MethodGet, "/", "", "", "")
	newCatalog().List(c)
	assertJSONCode(t, w, http.StatusUnauthorized, "missing_identity_headers")
}

// TC-A1-02: List → 200 when tenantID is present.
func TestCatalogList_WithTenant_Returns200(t *testing.T) {
	c, w := buildCtx(http.MethodGet, "/", "", validTenant, "")
	newCatalog().List(c)
	assertCode(t, w, http.StatusOK)
}

// TC-A1-03: List → resolveLocale falls back to "en" with no Accept-Language.
func TestCatalogList_DefaultLocale(t *testing.T) {
	var capturedLocale string
	h := NewCatalogHandler(func(locale string) []map[string]any {
		capturedLocale = locale
		return nil
	})
	c, _ := buildCtx(http.MethodGet, "/", "", validTenant, "")
	h.List(c)
	if capturedLocale != "en" {
		t.Errorf("expected locale 'en', got %q", capturedLocale)
	}
}

// TC-A1-04: resolveLocale strips past comma in Accept-Language.
func TestResolveLocale_StopsAtComma(t *testing.T) {
	got := resolveLocale("fr-FR,fr;q=0.9")
	if got != "fr-FR" {
		t.Errorf("expected 'fr-FR', got %q", got)
	}
}

// TC-A1-05: resolveLocale strips past semicolon in Accept-Language.
func TestResolveLocale_StopsAtSemicolon(t *testing.T) {
	got := resolveLocale("de;q=0.8")
	if got != "de" {
		t.Errorf("expected 'de', got %q", got)
	}
}

// TC-A1-06: resolveLocale returns the full value when no comma or semicolon present.
func TestResolveLocale_NoDelimiter(t *testing.T) {
	got := resolveLocale("ar")
	if got != "ar" {
		t.Errorf("expected 'ar', got %q", got)
	}
}

// TC-A1-07: resolveLocale returns "en" for empty Accept-Language.
func TestResolveLocale_Empty(t *testing.T) {
	got := resolveLocale("")
	if got != "en" {
		t.Errorf("expected 'en', got %q", got)
	}
}

// TC-A1-08: validProvider rejects unknown providers.
func TestValidProvider_Reject(t *testing.T) {
	if validProvider("discord") {
		t.Error("discord should not be a valid provider")
	}
}

// TC-A1-09: validProvider accepts slack and teams.
func TestValidProvider_Accept(t *testing.T) {
	if !validProvider("slack") {
		t.Error("slack should be valid")
	}
	if !validProvider("teams") {
		t.Error("teams should be valid")
	}
}
