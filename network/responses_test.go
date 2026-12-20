package network

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestResponses(t *testing.T) {
	var respHelper Responses

	tests := []struct {
		name        string
		call        func(w http.ResponseWriter, r *http.Request)
		wantStatus  int
		wantSuccess bool
		wantMessage string
		wantData    any
		expectBody  bool
	}{
		// 2xx
		{
			name: "RespondOk default message",
			call: func(w http.ResponseWriter, r *http.Request) {
				respHelper.RespondOk(w, r, map[string]any{"id": float64(1)})
			},
			wantStatus:  http.StatusOK,
			wantSuccess: true,
			wantMessage: "successful",
			wantData:    map[string]any{"id": float64(1)},
			expectBody:  true,
		},
		{
			name: "RespondOk custom message",
			call: func(w http.ResponseWriter, r *http.Request) {
				respHelper.RespondOk(w, r, "hello", "fetched")
			},
			wantStatus:  http.StatusOK,
			wantSuccess: true,
			wantMessage: "fetched",
			wantData:    "hello",
			expectBody:  true,
		},
		{
			name: "RespondCreated default message",
			call: func(w http.ResponseWriter, r *http.Request) {
				respHelper.RespondCreated(w, r, map[string]any{"id": float64(2)})
			},
			wantStatus:  http.StatusCreated,
			wantSuccess: true,
			wantMessage: "created successfully",
			wantData:    map[string]any{"id": float64(2)},
			expectBody:  true,
		},
		{
			name: "RespondCreated custom message",
			call: func(w http.ResponseWriter, r *http.Request) {
				respHelper.RespondCreated(w, r, nil, "car created")
			},
			wantStatus:  http.StatusCreated,
			wantSuccess: true,
			wantMessage: "car created",
			wantData:    nil,
			expectBody:  true,
		},
		{
			name: "RespondAccepted",
			call: func(w http.ResponseWriter, r *http.Request) {
				respHelper.RespondAccepted(w, r)
			},
			wantStatus:  http.StatusAccepted,
			wantSuccess: true,
			wantMessage: "process initiated",
			wantData:    nil,
			expectBody:  true,
		},
		{
			name: "RespondUpdated returns 204 with no body",
			call: func(w http.ResponseWriter, r *http.Request) {
				respHelper.RespondUpdated(w, r)
			},
			wantStatus: http.StatusNoContent,
			expectBody: false,
		},
		{
			name: "RespondDeleted returns 204 with no body",
			call: func(w http.ResponseWriter, r *http.Request) {
				respHelper.RespondDeleted(w, r)
			},
			wantStatus: http.StatusNoContent,
			expectBody: false,
		},

		// 4xx
		{
			name: "RespondBadRequest default message",
			call: func(w http.ResponseWriter, r *http.Request) {
				respHelper.RespondBadRequest(w, r)
			},
			wantStatus:  http.StatusBadRequest,
			wantSuccess: false,
			wantMessage: "bad request",
			wantData:    nil,
			expectBody:  true,
		},
		{
			name: "RespondBadRequest custom message",
			call: func(w http.ResponseWriter, r *http.Request) {
				respHelper.RespondBadRequest(w, r, "invalid year")
			},
			wantStatus:  http.StatusBadRequest,
			wantSuccess: false,
			wantMessage: "invalid year",
			wantData:    nil,
			expectBody:  true,
		},
		{
			name: "RespondUnauthorized",
			call: func(w http.ResponseWriter, r *http.Request) {
				respHelper.RespondUnauthorized(w, r)
			},
			wantStatus:  http.StatusUnauthorized,
			wantSuccess: false,
			wantMessage: "unauthorized",
			wantData:    nil,
			expectBody:  true,
		},
		{
			name: "RespondForbidden no data",
			call: func(w http.ResponseWriter, r *http.Request) {
				respHelper.RespondForbidden(w, r)
			},
			wantStatus:  http.StatusForbidden,
			wantSuccess: false,
			wantMessage: "forbidden",
			wantData:    nil,
			expectBody:  true,
		},
		{
			name: "RespondForbidden with data",
			call: func(w http.ResponseWriter, r *http.Request) {
				respHelper.RespondForbidden(w, r, map[string]any{"role": "guest"})
			},
			wantStatus:  http.StatusForbidden,
			wantSuccess: false,
			wantMessage: "forbidden",
			wantData:    map[string]any{"role": "guest"},
			expectBody:  true,
		},

		// 5xx
		{
			name: "RespondInternalServerError default message",
			call: func(w http.ResponseWriter, r *http.Request) {
				respHelper.RespondInternalServerError(w, r)
			},
			wantStatus:  http.StatusInternalServerError,
			wantSuccess: false,
			wantMessage: "internal server error",
			wantData:    nil,
			expectBody:  true,
		},
		{
			name: "RespondInternalServerError custom message",
			call: func(w http.ResponseWriter, r *http.Request) {
				respHelper.RespondInternalServerError(w, r, "db error")
			},
			wantStatus:  http.StatusInternalServerError,
			wantSuccess: false,
			wantMessage: "db error",
			wantData:    nil,
			expectBody:  true,
		},
		{
			name: "RespondBadGateway",
			call: func(w http.ResponseWriter, r *http.Request) {
				respHelper.RespondBadGateway(w, r)
			},
			wantStatus:  http.StatusBadGateway,
			wantSuccess: false,
			wantMessage: "bad gateway",
			wantData:    nil,
			expectBody:  true,
		},
		{
			name: "RespondServiceUnavailable",
			call: func(w http.ResponseWriter, r *http.Request) {
				respHelper.RespondServiceUnavailable(w, r, "maintenance")
			},
			wantStatus:  http.StatusServiceUnavailable,
			wantSuccess: false,
			wantMessage: "maintenance",
			wantData:    nil,
			expectBody:  true,
		},
		{
			name: "RespondGatewayTimeout",
			call: func(w http.ResponseWriter, r *http.Request) {
				respHelper.RespondGatewayTimeout(w, r)
			},
			wantStatus:  http.StatusGatewayTimeout,
			wantSuccess: false,
			wantMessage: "gateway timeout",
			wantData:    nil,
			expectBody:  true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/", nil)

			tc.call(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tc.wantStatus)
			}

			if !tc.expectBody {
				if rec.Body.Len() != 0 {
					t.Fatalf("expected empty body for %d, got %q", tc.wantStatus, rec.Body.String())
				}
				return
			}

			if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
				t.Fatalf("Content-Type = %q, want application/json", ct)
			}

			var got jsonRes
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatalf("invalid json %q: %v", rec.Body.String(), err)
			}
			if got.Success != tc.wantSuccess {
				t.Fatalf("success = %v, want %v", got.Success, tc.wantSuccess)
			}
			if got.Message != tc.wantMessage {
				t.Fatalf("message = %q, want %q", got.Message, tc.wantMessage)
			}
			if !reflect.DeepEqual(got.Data, tc.wantData) {
				t.Fatalf("data = %#v, want %#v", got.Data, tc.wantData)
			}
		})
	}
}

func TestMarshalErrorFallback(t *testing.T) {
	var respHelper Responses
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)

	// Channels cannot be marshaled to JSON
	respHelper.RespondOk(rec, req, make(chan int))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("Content-Type = %q, want application/json", ct)
	}

	var got jsonRes
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("invalid fallback json %q: %v", rec.Body.String(), err)
	}
	if got.Success || got.Message != "internal server error" || got.Data != nil {
		t.Fatalf("unexpected fallback body: %+v", got)
	}
}
