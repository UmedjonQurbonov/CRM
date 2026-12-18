package http_test

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	chiMiddleware "github.com/go-chi/chi/v5/middleware"
)

func dummyMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r)
	})
}

func setupFullProductRouter() http.Handler {
	r := chi.NewRouter()
	r.Use(chiMiddleware.CleanPath)

	r.Route("/api/v1", func(apiRouter chi.Router) {
		apiRouter.Group(func(pr chi.Router) {
			pr.Use(dummyMiddleware) // auth

			pr.Get("/products", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("list")) })
			pr.Get("/products/", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("list")) })
			pr.Get("/products/by-qr/{code}", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("by-qr")) })

			pr.Group(func(ownerRouter chi.Router) {
				ownerRouter.Use(dummyMiddleware) // owner only

				ownerRouter.Post("/products", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("create")) })
				ownerRouter.Post("/products/", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("create")) })
				ownerRouter.Post("/products/upload-image", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("upload-image")) })
				ownerRouter.Post("/products/upload-image/", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("upload-image")) })
				ownerRouter.Put("/products/{id}", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("update")) })
				ownerRouter.Put("/products/{id}/", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("update")) })
				ownerRouter.Post("/products/{id}/restock", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("restock")) })
				ownerRouter.Post("/products/{id}/restock/", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("restock")) })
				ownerRouter.Post("/products/{id}/image", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("image")) })
				ownerRouter.Post("/products/{id}/image/", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("image")) })
			})
		})
	})

	return r
}

func TestFullRouterMatches(t *testing.T) {
	router := setupFullProductRouter()

	// 1. Test multipart POST /api/v1/products/upload-image
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	part, _ := w.CreateFormFile("file", "test.png")
	part.Write([]byte("fake image data"))
	w.Close()

	req1 := httptest.NewRequest(http.MethodPost, "/api/v1/products/upload-image", &b)
	req1.Header.Set("Content-Type", w.FormDataContentType())
	rec1 := httptest.NewRecorder()
	router.ServeHTTP(rec1, req1)

	t.Logf("POST /api/v1/products/upload-image: status=%d, body=%s", rec1.Code, rec1.Body.String())
	if rec1.Code != 200 {
		t.Fatalf("expected 200, got %d", rec1.Code)
	}

	// 2. Test POST /api/v1/products/6ba7b810-9dad-11d1-80b4-00c04fd430c8/restock
	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/products/6ba7b810-9dad-11d1-80b4-00c04fd430c8/restock", bytes.NewBufferString(`{"quantity":5}`))
	req2.Header.Set("Content-Type", "application/json")
	rec2 := httptest.NewRecorder()
	router.ServeHTTP(rec2, req2)

	t.Logf("POST /api/v1/products/{id}/restock: status=%d, body=%s", rec2.Code, rec2.Body.String())
	if rec2.Code != 200 {
		t.Fatalf("expected 200, got %d", rec2.Code)
	}
}
