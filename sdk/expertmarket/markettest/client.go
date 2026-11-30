// Package markettest serves synthetic marketplace responses without network access.
package markettest

import (
	"net/http"
	"net/http/httptest"
)

type transport func(http.ResponseWriter, *http.Request)

func (serve transport) RoundTrip(r *http.Request) (*http.Response, error) {
	w := httptest.NewRecorder()
	serve(w, r)
	return w.Result(), nil
}

// Client dispatches every request, including redirects, to the fixture handler.
func Client(handler http.HandlerFunc) *http.Client {
	return &http.Client{Transport: transport(handler)}
}
