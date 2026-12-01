package route

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"comics/api/middleware"
	"comics/domain"
	comicrepo "comics/internal/repo/comics"
	"comics/internal/tokenutil"
	"comics/internal/usecase"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	_ "modernc.org/sqlite"
)

const catalogTestAccessSecret = "catalog-test-access-secret"

func newComicTestRouter(comics domain.ComicUseCase) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()

	public := router.Group("/")
	catalogReadRouter(comics, public)

	admin := router.Group("/")
	admin.Use(
		middleware.BearerAuthenticationMiddleware(catalogTestAccessSecret),
		middleware.RoleMiddleware(tokenutil.RoleAdmin),
	)
	catalogAdminRouter(comics, admin)
	return router
}

func catalogTokenForRole(t *testing.T, role string) string {
	t.Helper()
	token, err := tokenutil.GenerateTokenWithRole(
		uuid.New(),
		[]byte(catalogTestAccessSecret),
		time.Minute,
		role,
	)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func authorizeCatalogRequest(t *testing.T, req *http.Request, role string) {
	t.Helper()
	req.Header.Set(
		middleware.KeyAuthorization,
		"Bearer "+catalogTokenForRole(t, role),
	)
	req.Header.Set(middleware.KeyAccept, middleware.ContentTypeJSON)
}

func newTestComicService(t *testing.T) domain.ComicUseCase {
	t.Helper()

	dbPath := filepath.Join(t.TempDir(), "comics.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`
		CREATE TABLE comics (
			id INTEGER NOT NULL PRIMARY KEY AUTOINCREMENT,
			titles TEXT NOT NULL,
			current_chap INTEGER NOT NULL DEFAULT 0,
			cover TEXT NOT NULL DEFAULT '',
			last_update INTEGER NOT NULL,
			com_type INTEGER NOT NULL DEFAULT 0,
			status INTEGER NOT NULL DEFAULT 0,
			published_in TEXT NOT NULL DEFAULT '0',
			genres TEXT NOT NULL DEFAULT '0',
			description TEXT NOT NULL DEFAULT '',
			author TEXT NOT NULL DEFAULT '',
			track BOOLEAN NOT NULL DEFAULT 0,
			viewed_chap INTEGER NOT NULL DEFAULT 0,
			rating INTEGER NOT NULL DEFAULT 0,
			deleted BOOLEAN NOT NULL DEFAULT 0,
			cover_visible BOOLEAN NOT NULL DEFAULT 1
		)
	`)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	repo, err := comicrepo.NewSQLiteComicRepository(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	comics := usecase.NewComicService(repo, nil)
	t.Cleanup(func() { _ = comics.Close() })
	return comics
}

func TestComicsRouterRejectsInvalidPathID(t *testing.T) {
	router := newComicTestRouter(newTestComicService(t))

	req := httptest.NewRequest(http.MethodGet, "/comics/not-a-number", nil)
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)

	if res.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", res.Code, res.Body.String())
	}
}

func TestComicsRouterRejectsInvalidPaginationQuery(t *testing.T) {
	router := newComicTestRouter(newTestComicService(t))

	for _, path := range []string{
		"/comics?from=bad",
		"/comics?limit=bad",
		"/comics/search/sample?from=bad",
		"/comics/search/sample?limit=bad",
	} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)

		if res.Code != http.StatusBadRequest {
			t.Fatalf("%s: expected 400, got %d: %s", path, res.Code, res.Body.String())
		}
	}
}

func TestComicsRouterRejectsExplicitEmptyTitleUpdate(t *testing.T) {
	router := newComicTestRouter(newTestComicService(t))

	createReq := httptest.NewRequest(
		http.MethodPost,
		"/comics",
		bytes.NewBufferString(`{"titles":["Original"]}`),
	)
	createReq.Header.Set("Content-Type", "application/json")
	authorizeCatalogRequest(t, createReq, tokenutil.RoleAdmin)
	createRes := httptest.NewRecorder()
	router.ServeHTTP(createRes, createReq)
	if createRes.Code != http.StatusCreated {
		t.Fatalf("expected create 201, got %d: %s", createRes.Code, createRes.Body.String())
	}

	updateReq := httptest.NewRequest(
		http.MethodPut,
		"/comics/1",
		bytes.NewBufferString(`{"titles":[]}`),
	)
	updateReq.Header.Set("Content-Type", "application/json")
	authorizeCatalogRequest(t, updateReq, tokenutil.RoleAdmin)
	updateRes := httptest.NewRecorder()
	router.ServeHTTP(updateRes, updateReq)
	if updateRes.Code != http.StatusBadRequest {
		t.Fatalf("expected update 400, got %d: %s", updateRes.Code, updateRes.Body.String())
	}
}

func TestComicsRouterRejectsDuplicateCreate(t *testing.T) {
	router := newComicTestRouter(newTestComicService(t))

	createReq := httptest.NewRequest(
		http.MethodPost,
		"/comics",
		bytes.NewBufferString(`{"titles":["Duplicate hero"],"com_type":3}`),
	)
	createReq.Header.Set("Content-Type", "application/json")
	authorizeCatalogRequest(t, createReq, tokenutil.RoleAdmin)
	createRes := httptest.NewRecorder()
	router.ServeHTTP(createRes, createReq)
	if createRes.Code != http.StatusCreated {
		t.Fatalf("expected create 201, got %d: %s", createRes.Code, createRes.Body.String())
	}

	dupReq := httptest.NewRequest(
		http.MethodPost,
		"/comics",
		bytes.NewBufferString(`{"titles":["duplicate hero"],"com_type":3}`),
	)
	dupReq.Header.Set("Content-Type", "application/json")
	authorizeCatalogRequest(t, dupReq, tokenutil.RoleAdmin)
	dupRes := httptest.NewRecorder()
	router.ServeHTTP(dupRes, dupReq)
	if dupRes.Code != http.StatusConflict {
		t.Fatalf("expected duplicate 409, got %d: %s", dupRes.Code, dupRes.Body.String())
	}
}

func TestScrapeReturnsSuccessWithMockRunner(t *testing.T) {
	svc := &scrapeStubComicService{ComicUseCase: newTestComicService(t)}
	router := newComicTestRouter(svc)

	req := httptest.NewRequest(http.MethodGet, "/scrape", nil)
	authorizeCatalogRequest(t, req, tokenutil.RoleAdmin)
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)

	if res.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", res.Code, res.Body.String())
	}
}

type scrapeStubComicService struct {
	domain.ComicUseCase
}

func (s *scrapeStubComicService) Scrape(context.Context) error {
	return nil
}

func (s *scrapeStubComicService) ScrapeStart(context.Context) error {
	return nil
}

func (s *scrapeStubComicService) ScrapeStatus(context.Context) (domain.ScrapeStatus, error) {
	return domain.ScrapeStatus{}, nil
}

func TestScrapeStatusEndpoint(t *testing.T) {
	svc := newTestComicService(t)
	router := newComicTestRouter(svc)

	req := httptest.NewRequest(http.MethodGet, "/scrape/status", nil)
	authorizeCatalogRequest(t, req, tokenutil.RoleAdmin)
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)

	if res.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", res.Code, res.Body.String())
	}
}

func TestIntValueAcceptsString(t *testing.T) {
	value, ok := intValue("7")
	if !ok || value != 7 {
		t.Fatalf("expected parsed string int, got ok=%v value=%d", ok, value)
	}
}

func putComicJSON(t *testing.T, router http.Handler, id int, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPut, "/comics/"+strconv.Itoa(id), bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	authorizeCatalogRequest(t, req, tokenutil.RoleAdmin)
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)
	return res
}

func TestUpdateComicAcceptsPipeJoinedTitlesString(t *testing.T) {
	router := newComicTestRouter(newTestComicService(t))

	createReq := httptest.NewRequest(
		http.MethodPost,
		"/comics",
		bytes.NewBufferString(`{"titles":["The former strongest hero lives as a","The former strongest hero lives as a side character"],"com_type":3}`),
	)
	createReq.Header.Set("Content-Type", "application/json")
	authorizeCatalogRequest(t, createReq, tokenutil.RoleAdmin)
	createRes := httptest.NewRecorder()
	router.ServeHTTP(createRes, createReq)
	if createRes.Code != http.StatusCreated {
		t.Fatalf("create expected 201, got %d: %s", createRes.Code, createRes.Body.String())
	}

	// The edit form sends the titles box as one pipe-joined string.
	res := putComicJSON(t, router, 1, `{"titles":"The former strongest hero lives as a side character"}`)
	if res.Code != http.StatusOK {
		t.Fatalf("update expected 200, got %d: %s", res.Code, res.Body.String())
	}
	var updated struct {
		Titles []string `json:"titles"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &updated); err != nil {
		t.Fatal(err)
	}
	if len(updated.Titles) != 1 || updated.Titles[0] != "The former strongest hero lives as a side character" {
		t.Fatalf("expected the truncated title to be removed, got %#v", updated.Titles)
	}

	res = putComicJSON(t, router, 1, `{"titles":"First title | Second title||  "}`)
	if res.Code != http.StatusOK {
		t.Fatalf("update expected 200, got %d: %s", res.Code, res.Body.String())
	}
	if err := json.Unmarshal(res.Body.Bytes(), &updated); err != nil {
		t.Fatal(err)
	}
	if len(updated.Titles) != 2 || updated.Titles[0] != "First title" || updated.Titles[1] != "Second title" {
		t.Fatalf("expected trimmed split titles, got %#v", updated.Titles)
	}
}

func TestUpdateComicRejectsUnparseableTitles(t *testing.T) {
	router := newComicTestRouter(newTestComicService(t))

	createReq := httptest.NewRequest(
		http.MethodPost,
		"/comics",
		bytes.NewBufferString(`{"titles":["Original"],"com_type":3}`),
	)
	createReq.Header.Set("Content-Type", "application/json")
	authorizeCatalogRequest(t, createReq, tokenutil.RoleAdmin)
	createRes := httptest.NewRecorder()
	router.ServeHTTP(createRes, createReq)
	if createRes.Code != http.StatusCreated {
		t.Fatalf("create expected 201, got %d: %s", createRes.Code, createRes.Body.String())
	}

	for _, body := range []string{`{"titles":42}`, `{"titles":{"a":1}}`, `{"titles":true}`, `{"titles":"  |  "}`} {
		res := putComicJSON(t, router, 1, body)
		if res.Code != http.StatusBadRequest {
			t.Fatalf("%s: expected 400 instead of silently ignoring titles, got %d: %s", body, res.Code, res.Body.String())
		}
	}
}

func TestUpdateComicAcceptsStringViewedChap(t *testing.T) {
	router := newComicTestRouter(newTestComicService(t))

	createReq := httptest.NewRequest(
		http.MethodPost,
		"/comics",
		bytes.NewBufferString(`{"titles":["Trapped"],"com_type":3,"current_chap":80,"cover":"cover.webp","track":true}`),
	)
	createReq.Header.Set("Content-Type", "application/json")
	authorizeCatalogRequest(t, createReq, tokenutil.RoleAdmin)
	createRes := httptest.NewRecorder()
	router.ServeHTTP(createRes, createReq)
	if createRes.Code != http.StatusCreated {
		t.Fatalf("create expected 201, got %d: %s", createRes.Code, createRes.Body.String())
	}

	patchReq := httptest.NewRequest(
		http.MethodPut,
		"/comics/1",
		bytes.NewBufferString(`{"viewed_chap":"7"}`),
	)
	patchReq.Header.Set("Content-Type", "application/json")
	authorizeCatalogRequest(t, patchReq, tokenutil.RoleAdmin)
	patchRes := httptest.NewRecorder()
	router.ServeHTTP(patchRes, patchReq)
	if patchRes.Code != http.StatusOK {
		t.Fatalf("update expected 200, got %d: %s", patchRes.Code, patchRes.Body.String())
	}
	if !strings.Contains(patchRes.Body.String(), `"viewed_chap":7`) {
		t.Fatalf("expected viewed_chap in response, got %s", patchRes.Body.String())
	}
}

func TestCORSMiddlewareAllowsConfiguredOrigin(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(corsMiddleware("http://localhost:3000"))
	router.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "UP"})
	})

	req := httptest.NewRequest(http.MethodOptions, "/health", nil)
	req.Header.Set("Origin", "http://localhost:3000")
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)

	if res.Code != http.StatusNoContent {
		t.Fatalf("expected 204, got %d: %s", res.Code, res.Body.String())
	}
	if got := res.Header().Get("Access-Control-Allow-Origin"); got != "http://localhost:3000" {
		t.Fatalf("expected CORS origin header, got %q", got)
	}
	if got := res.Header().Get("Access-Control-Allow-Credentials"); got != "true" {
		t.Fatalf("expected credentials CORS header, got %q", got)
	}
	if got := res.Header().Get("Access-Control-Allow-Headers"); !strings.Contains(got, "Authorization") {
		t.Fatalf("expected Authorization in CORS allow headers, got %q", got)
	}
	if got := res.Header().Get("Access-Control-Allow-Methods"); !strings.Contains(got, "PATCH") {
		t.Fatalf("expected mutation methods in CORS allow methods, got %q", got)
	}
}

func TestCORSMiddlewareAllowsTailscaleDevOrigin(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(corsMiddleware("http://*.ts.net:3000"))
	router.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "UP"})
	})

	req := httptest.NewRequest(http.MethodOptions, "/health", nil)
	req.Header.Set("Origin", "http://realme.persian-nominal.ts.net:3000")
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)

	if res.Code != http.StatusNoContent {
		t.Fatalf("expected 204, got %d: %s", res.Code, res.Body.String())
	}
	if got := res.Header().Get("Access-Control-Allow-Origin"); got != "http://realme.persian-nominal.ts.net:3000" {
		t.Fatalf("expected CORS origin header, got %q", got)
	}
}

func TestUpdateCoverVisibilityAcceptsAdminBearer(t *testing.T) {
	service := newTestComicService(t)
	router := newComicTestRouter(service)

	createReq := httptest.NewRequest(
		http.MethodPost,
		"/comics",
		bytes.NewBufferString(`{"titles":["Cover test"],"cover":"cover.webp"}`),
	)
	createReq.Header.Set("Content-Type", "application/json")
	authorizeCatalogRequest(t, createReq, tokenutil.RoleAdmin)
	createRes := httptest.NewRecorder()
	router.ServeHTTP(createRes, createReq)
	if createRes.Code != http.StatusCreated {
		t.Fatalf("create expected 201, got %d: %s", createRes.Code, createRes.Body.String())
	}

	coverReq := httptest.NewRequest(
		http.MethodPatch,
		"/comics/1/cover-visibility",
		bytes.NewBufferString(`{"cover":"cover.webp","cover_visible":false}`),
	)
	coverReq.Header.Set("Content-Type", "application/json")
	authorizeCatalogRequest(t, coverReq, tokenutil.RoleAdmin)
	coverRes := httptest.NewRecorder()
	router.ServeHTTP(coverRes, coverReq)

	if coverRes.Code != http.StatusOK {
		t.Fatalf("cover update expected 200, got %d: %s", coverRes.Code, coverRes.Body.String())
	}
	if !strings.Contains(coverRes.Body.String(), `"cover_visible":false`) {
		t.Fatalf("expected hidden cover in response, got %s", coverRes.Body.String())
	}
}

func TestMergePutAcceptsAdminBearer(t *testing.T) {
	service := newTestComicService(t)
	for _, comic := range []domain.Comic{
		{Titles: []string{"Merge base"}, ComType: 3},
		{Titles: []string{"Merge duplicate"}, ComType: 3},
	} {
		if _, err := service.Create(context.Background(), comic); err != nil {
			t.Fatal(err)
		}
	}
	router := newComicTestRouter(service)
	req := httptest.NewRequest(http.MethodPut, "/comics/1/2", nil)
	authorizeCatalogRequest(t, req, tokenutil.RoleAdmin)
	res := httptest.NewRecorder()

	router.ServeHTTP(res, req)

	if res.Code != http.StatusOK {
		t.Fatalf("PUT merge expected 200, got %d: %s", res.Code, res.Body.String())
	}
}
