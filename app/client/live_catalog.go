package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// The catalog on a real Hub: agentd's /v1/catalog (internal/library,
// catalogapi.go). The phone asks its Hub the same way.

var (
	_ CatalogSource    = (*Live)(nil)
	_ CatalogInstaller = (*Live)(nil)
)

// wireServed is GET /v1/catalog.
type wireServed struct {
	Catalog   *Catalog            `json:"catalog"`
	Fetched   time.Time           `json:"fetched"`
	Offline   bool                `json:"offline"`
	Installed map[string]string   `json:"installed"`
	Skills    map[string][]string `json:"installed_skills"`
}

// catalogDo is agentd's do for the catalog: a failure keeps its code
// (CatalogError), and a Hub without the route is ErrHubTooOld.
func (a *Agentd) catalogDo(ctx context.Context, method, path string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, a.url(path), rd)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := httpClient(a.HTTP).Do(req)
	if err != nil {
		return &CatalogError{Code: "hub", Msg: err.Error()}
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 32<<20))
	if err != nil {
		return err
	}
	if res.StatusCode >= 300 {
		var e struct {
			Error string `json:"error"`
			Code  string `json:"code"`
		}
		if json.Unmarshal(b, &e) != nil || e.Error == "" {
			if res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusMethodNotAllowed {
				return ErrHubTooOld // the mux's own "404 page not found"
			}
			return fmt.Errorf("agentd: %s %s: %s", method, path, res.Status)
		}
		return &CatalogError{Code: e.Code, Msg: e.Error}
	}
	if s, ok := out.(*string); ok {
		*s = string(b)
		return nil
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(b, out)
}

func (l *Live) Catalog(ctx context.Context) (*Catalog, error) {
	var w wireServed
	if err := l.agentd.catalogDo(ctx, "GET", "/v1/catalog", nil, &w); err != nil {
		return nil, err
	}
	if w.Catalog == nil {
		return nil, &CatalogError{Code: "no-catalog", Msg: "the Hub has no catalog"}
	}
	c := w.Catalog
	c.Offline, c.Fetched = w.Offline, w.Fetched
	for i := range c.Items {
		c.Items[i].Installed = w.Installed[c.Items[i].ID]
		c.Items[i].InstalledSkills = w.Skills[c.Items[i].ID]
	}
	return c, nil
}

func (l *Live) PlanCatalog(ctx context.Context, id string, skills []string) (*CatalogPlan, error) {
	q := url.Values{"id": {id}}
	for _, s := range skills {
		q.Add("skill", s)
	}
	var p CatalogPlan
	if err := l.agentd.catalogDo(ctx, "GET", "/v1/catalog/plan?"+q.Encode(), nil, &p); err != nil {
		return nil, err
	}
	return &p, nil
}

func (l *Live) InstallCatalog(ctx context.Context, id string, o CatalogInstallOptions) error {
	body := map[string]any{"id": id, "skills": o.Skills, "secrets": o.Secrets, "params": o.Params}
	err := l.agentd.catalogDo(ctx, "POST", "/v1/catalog/install", body, nil)
	if err == nil {
		l.wake() // the library changed: the Installed tab shows it
	}
	return err
}

func (l *Live) RemoveCatalog(ctx context.Context, id string) error {
	err := l.agentd.catalogDo(ctx, "POST", "/v1/catalog/remove", map[string]string{"id": id}, nil)
	if err == nil {
		l.wake()
	}
	return err
}

func (l *Live) SkillMD(ctx context.Context, id, skill string) (string, error) {
	q := url.Values{"id": {id}}
	if skill != "" {
		q.Set("skill", skill)
	}
	var text string
	return text, l.agentd.catalogDo(ctx, "GET", "/v1/catalog/skillmd?"+q.Encode(), nil, &text)
}
