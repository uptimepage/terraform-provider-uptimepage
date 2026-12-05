package client

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func ptr[T any](v T) *T { return &v }

func TestCreateStatusPage_SendsIdentityOnly(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/status-pages" {
			t.Errorf("got %s %s, want POST /api/v1/status-pages", r.Method, r.URL.Path)
		}
		var in map[string]any
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &in)
		if _, has := in["branding"]; has {
			t.Errorf("create body must not carry branding: %s", body)
		}
		if in["slug"] != "acme" {
			t.Errorf("slug = %v", in["slug"])
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"p1","slug":"acme","name":"Acme","enabled":true,"public_style":"default","show_powered_by":true}`))
	}))
	defer srv.Close()

	c := New(srv.URL, "tok", "", srv.Client())
	got, err := c.CreateStatusPage(context.Background(), NewStatusPage{Slug: "acme", Name: "Acme", Enabled: true})
	if err != nil {
		t.Fatalf("CreateStatusPage: %v", err)
	}
	if got.ID != "p1" || got.PublicStyle != "default" || !got.ShowPoweredBy {
		t.Errorf("decoded page = %+v", got)
	}
}

func TestUpdateStatusPage_CarriesSearchVisibilityAndWebsite(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var raw struct {
			Branding map[string]json.RawMessage `json:"branding"`
		}
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &raw)
		if got := string(raw.Branding["public_hide_from_search"]); got != "true" {
			t.Errorf("public_hide_from_search = %s, want true", got)
		}
		if got := string(raw.Branding["public_website_url"]); got != `"https://acme.example"` {
			t.Errorf("public_website_url = %s", got)
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"id":"p1","slug":"acme","name":"Acme","enabled":true,"public_style":"default",` +
			`"show_powered_by":true,"public_hide_from_search":true,"public_website_url":"https://acme.example"}`))
	}))
	defer srv.Close()

	c := New(srv.URL, "tok", "", srv.Client())
	got, err := c.UpdateStatusPage(context.Background(), "p1", StatusPageUpdate{
		Name: "Acme", Slug: "acme", Enabled: true,
		Branding: StatusBranding{
			PublicHideFromSearch: ptr(true),
			PublicWebsiteURL:     ptr("https://acme.example"),
		},
	})
	if err != nil {
		t.Fatalf("UpdateStatusPage: %v", err)
	}
	if !got.PublicHideFromSearch {
		t.Error("public_hide_from_search should decode as true")
	}
	if got.PublicWebsiteURL == nil || *got.PublicWebsiteURL != "https://acme.example" {
		t.Errorf("public_website_url = %v", got.PublicWebsiteURL)
	}
}

func TestUpdateStatusPage_SendsAndDecodesLocale(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var raw map[string]json.RawMessage
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &raw)
		if got := string(raw["public_locale"]); got != `"de"` {
			t.Errorf("public_locale = %s, want \"de\"", got)
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"id":"p1","slug":"acme","name":"Acme","enabled":true,"public_style":"default",` +
			`"show_powered_by":true,"public_hide_from_search":false,"public_locale":"de"}`))
	}))
	defer srv.Close()

	c := New(srv.URL, "tok", "", srv.Client())
	got, err := c.UpdateStatusPage(context.Background(), "p1", StatusPageUpdate{
		Name: "Acme", Slug: "acme", PublicLocale: ptr("de"),
	})
	if err != nil {
		t.Fatalf("UpdateStatusPage: %v", err)
	}
	if got.PublicLocale == nil || *got.PublicLocale != "de" {
		t.Errorf("public_locale = %v, want de", got.PublicLocale)
	}
}

func TestUpdateStatusPage_SendsAndDecodesTimezone(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var raw map[string]json.RawMessage
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &raw)
		if got := string(raw["public_timezone"]); got != `"Europe/Berlin"` {
			t.Errorf("public_timezone = %s, want \"Europe/Berlin\"", got)
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"id":"p1","slug":"acme","name":"Acme","enabled":true,"public_style":"default",` +
			`"show_powered_by":true,"public_hide_from_search":false,"public_timezone":"Europe/Berlin"}`))
	}))
	defer srv.Close()

	c := New(srv.URL, "tok", "", srv.Client())
	got, err := c.UpdateStatusPage(context.Background(), "p1", StatusPageUpdate{
		Name: "Acme", Slug: "acme", PublicTimezone: ptr("Europe/Berlin"),
	})
	if err != nil {
		t.Fatalf("UpdateStatusPage: %v", err)
	}
	if got.PublicTimezone == nil || *got.PublicTimezone != "Europe/Berlin" {
		t.Errorf("public_timezone = %v, want Europe/Berlin", got.PublicTimezone)
	}
}

// The read shape the API answers for a private page, as written by its own
// serializer.
func TestGetStatusPage_DecodesAccess(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"id":"p1","slug":"weber","name":"Autohaus Weber","enabled":true,` +
			`"public_style":"default","show_powered_by":true,"public_hide_from_search":false,` +
			`"access":{"protected":true,"session_days":30,"email":{"enabled":false,"passkeys_enabled":false,` +
			`"recheck_days":90},"password":{"enabled":true},` +
			`"rules":[{"kind":"domain","value":"dealer.example"}]}}`))
	}))
	defer srv.Close()

	got, err := New(srv.URL, "tok", "", srv.Client()).GetStatusPage(context.Background(), "p1")
	if err != nil {
		t.Fatalf("GetStatusPage: %v", err)
	}
	a := got.Access
	if a == nil || !a.Protected || a.Email.Enabled || a.Email.PasskeysEnabled ||
		a.SessionDays == nil || *a.SessionDays != 30 || !a.Password.Enabled || a.Password.Value != nil ||
		a.Email.RecheckDays == nil || *a.Email.RecheckDays != 90 ||
		len(a.Rules) != 1 || a.Rules[0] != (PageAccessRule{Kind: AccessRuleDomain, Value: "dealer.example"}) {
		t.Errorf("access = %+v", a)
	}
}

// A cleared website must travel as null, never be omitted, or the API keeps the
// old link.
func TestUpdateStatusPage_ClearedWebsiteMarshalsNull(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var raw struct {
			Branding map[string]json.RawMessage `json:"branding"`
		}
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &raw)
		v, has := raw.Branding["public_website_url"]
		if !has || string(v) != "null" {
			t.Errorf("public_website_url = %s (has=%v), want null", v, has)
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"id":"p1","slug":"acme","name":"Acme","enabled":true,"public_style":"default","show_powered_by":true,"public_hide_from_search":false}`))
	}))
	defer srv.Close()

	c := New(srv.URL, "tok", "", srv.Client())
	got, err := c.UpdateStatusPage(context.Background(), "p1", StatusPageUpdate{Name: "Acme", Slug: "acme"})
	if err != nil {
		t.Fatalf("UpdateStatusPage: %v", err)
	}
	if got.PublicWebsiteURL != nil {
		t.Errorf("cleared website should decode as nil, got %q", *got.PublicWebsiteURL)
	}
	if got.PublicHideFromSearch {
		t.Error("public_hide_from_search should decode as false")
	}
}

func TestUpdateStatusPage_NilBrandingMarshalsNull(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPatch || r.URL.Path != "/api/v1/status-pages/p1" {
			t.Errorf("got %s %s", r.Method, r.URL.Path)
		}
		// A nil display name must travel as JSON null (clear), not be omitted.
		var raw struct {
			Branding map[string]json.RawMessage `json:"branding"`
		}
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &raw)
		v, has := raw.Branding["public_display_name"]
		if !has || string(v) != "null" {
			t.Errorf("public_display_name = %s (has=%v), want null", v, has)
		}
		if got := string(raw.Branding["public_brand_color"]); got != `"#0a0"` {
			t.Errorf("public_brand_color = %s, want \"#0a0\"", got)
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"id":"p1","slug":"acme","name":"Acme","enabled":false,"public_brand_color":"#0a0","public_style":"dark","show_powered_by":false}`))
	}))
	defer srv.Close()

	c := New(srv.URL, "tok", "", srv.Client())
	got, err := c.UpdateStatusPage(context.Background(), "p1", StatusPageUpdate{
		Name: "Acme", Slug: "acme", Enabled: false,
		Branding: StatusBranding{
			PublicBrandColor: ptr("#0a0"),
			PublicStyle:      ptr("dark"),
		},
	})
	if err != nil {
		t.Fatalf("UpdateStatusPage: %v", err)
	}
	if got.PublicStyle != "dark" || got.PublicBrandColor == nil || *got.PublicBrandColor != "#0a0" {
		t.Errorf("decoded = %+v", got)
	}
}

func TestAddComponent_PostsTargetAnd204(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/status-pages/p1/components" {
			t.Errorf("got %s %s", r.Method, r.URL.Path)
		}
		var in NewStatusPageComponent
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &in)
		if in.TargetID != "t1" || in.SortOrder != 3 {
			t.Errorf("decoded = %+v", in)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	c := New(srv.URL, "tok", "", srv.Client())
	err := c.AddComponent(context.Background(), "p1", NewStatusPageComponent{TargetID: "t1", SortOrder: 3})
	if err != nil {
		t.Fatalf("AddComponent: %v", err)
	}
}

func TestAddComponent_ConflictSurfacesAPIError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"error":{"code":"COMPONENT_ALREADY_ON_PAGE","message":"already on page"}}`))
	}))
	defer srv.Close()

	c := New(srv.URL, "tok", "", srv.Client())
	err := c.AddComponent(context.Background(), "p1", NewStatusPageComponent{TargetID: "t1"})
	ae, ok := err.(*APIError)
	if !ok || ae.Code != "COMPONENT_ALREADY_ON_PAGE" {
		t.Fatalf("want COMPONENT_ALREADY_ON_PAGE APIError, got %v", err)
	}
}

func TestListComponents_DecodesArray(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[{"target_id":"t1","monitor_name":"API","public_name":"API (public)","public_description":null,"public_group":"Core","sort_order":0}]`))
	}))
	defer srv.Close()

	c := New(srv.URL, "tok", "", srv.Client())
	got, err := c.ListComponents(context.Background(), "p1")
	if err != nil {
		t.Fatalf("ListComponents: %v", err)
	}
	if len(got) != 1 || got[0].TargetID != "t1" || got[0].MonitorName != "API" {
		t.Fatalf("decoded = %+v", got)
	}
	if got[0].PublicName == nil || *got[0].PublicName != "API (public)" {
		t.Errorf("public_name = %v", got[0].PublicName)
	}
	if got[0].PublicDescription != nil {
		t.Errorf("public_description = %v, want nil", got[0].PublicDescription)
	}
}

func TestListComponents_DecodesSectionID(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[{"target_id":"t1","section_id":"s1","monitor_name":"NS","sort_order":0},{"target_id":"t2","section_id":null,"monitor_name":"API","sort_order":1}]`))
	}))
	defer srv.Close()

	c := New(srv.URL, "tok", "", srv.Client())
	got, err := c.ListComponents(context.Background(), "p1")
	if err != nil {
		t.Fatalf("ListComponents: %v", err)
	}
	if got[0].SectionID == nil || *got[0].SectionID != "s1" || got[1].SectionID != nil {
		t.Errorf("section ids = %v, %v", got[0].SectionID, got[1].SectionID)
	}
}

// An empty update is the reset a section member gets: it clears the overrides
// and sends no sort_order, so the member keeps its place in the section.
func TestUpdateComponent_EmptyClearsOnlyTheOverrides(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPatch || r.URL.Path != "/api/v1/status-pages/p1/components/t1" {
			t.Errorf("got %s %s", r.Method, r.URL.Path)
		}
		body, _ := io.ReadAll(r.Body)
		if string(body) != `{"public_name":null,"public_description":null,"public_group":null}` {
			t.Errorf("body = %s", body)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	c := New(srv.URL, "tok", "", srv.Client())
	if err := c.UpdateComponent(context.Background(), "p1", "t1", StatusPageComponentUpdate{}); err != nil {
		t.Fatalf("UpdateComponent: %v", err)
	}
}

func TestCreateSection_OmitsAnUnsetHeading(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/status-pages/p1/sections" {
			t.Errorf("got %s %s", r.Method, r.URL.Path)
		}
		body, _ := io.ReadAll(r.Body)
		if string(body) != `{"group_id":"g1"}` {
			t.Errorf("body = %s", body)
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"s1","group_id":"g1","group_name":"dns","heading":null,"members":["t1"],"left_off":0,"created_at":"2026-10-29T00:00:00Z"}`))
	}))
	defer srv.Close()

	c := New(srv.URL, "tok", "", srv.Client())
	got, err := c.CreateSection(context.Background(), "p1", NewStatusPageSection{GroupID: "g1"})
	if err != nil {
		t.Fatalf("CreateSection: %v", err)
	}
	if got.ID != "s1" || got.Heading != nil || got.LeftOff != 0 {
		t.Errorf("decoded = %+v", got)
	}
}

func TestCreateSection_SendsTheMemberDisplay(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if string(body) != `{"group_id":"g1","member_display":"hidden"}` {
			t.Errorf("body = %s", body)
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"s1","group_id":"g1","group_name":"dns","heading":null,"member_display":"hidden","members":["t1"],"left_off":0,"created_at":"2026-10-29T00:00:00Z"}`))
	}))
	defer srv.Close()

	c := New(srv.URL, "tok", "", srv.Client())
	got, err := c.CreateSection(context.Background(), "p1", NewStatusPageSection{GroupID: "g1", MemberDisplay: MemberDisplayHidden})
	if err != nil {
		t.Fatalf("CreateSection: %v", err)
	}
	if got.MemberDisplay != MemberDisplayHidden {
		t.Errorf("decoded = %+v", got)
	}
}

func TestUpdateSection_SendsTheMemberDisplay(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if string(body) != `{"heading":"DNS","member_display":"collapsed"}` {
			t.Errorf("body = %s", body)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	c := New(srv.URL, "tok", "", srv.Client())
	heading := "DNS"
	err := c.UpdateSection(context.Background(), "p1", "s1", StatusPageSectionUpdate{Heading: &heading, MemberDisplay: MemberDisplayCollapsed})
	if err != nil {
		t.Fatalf("UpdateSection: %v", err)
	}
}

// A null heading goes back to the group's name; omitting it would not parse
// as a change.
func TestUpdateSection_SendsANullHeading(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPatch || r.URL.Path != "/api/v1/status-pages/p1/sections/s1" {
			t.Errorf("got %s %s", r.Method, r.URL.Path)
		}
		body, _ := io.ReadAll(r.Body)
		if string(body) != `{"heading":null}` {
			t.Errorf("body = %s", body)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	c := New(srv.URL, "tok", "", srv.Client())
	if err := c.UpdateSection(context.Background(), "p1", "s1", StatusPageSectionUpdate{}); err != nil {
		t.Fatalf("UpdateSection: %v", err)
	}
}

func TestHasCode_SeesThroughWrapping(t *testing.T) {
	err := fmt.Errorf("remove: %w", &APIError{Status: 409, Code: CodeSectionMember})
	if !HasCode(err, CodeSectionMember) || HasCode(err, CodeComponentAlreadyOnPage) || HasCode(nil, CodeSectionMember) {
		t.Error("HasCode misread the error")
	}
}
