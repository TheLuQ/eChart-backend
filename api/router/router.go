package router

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	bandauth "github.com/TheLuQ/eChart-backend/auth"
	"github.com/TheLuQ/eChart-backend/firestore"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" {
			w.Header().Set("Access-Control-Allow-Origin", origin)
		}
		w.Header().Set("Access-Control-Allow-Credentials", "true")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Content-Length, Accept-Encoding, X-CSRF-Token, Authorization, accept, origin, Cache-Control, X-Requested-With")
		w.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS, GET, PUT")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

type SheetQueryRequest struct {
	GroupKeys []string `json:"group_keys"`
}

type EventQueryRequest struct {
	IDs []string `json:"ids"`
}

type TitleResponse struct {
	Title       string    `json:"title"`
	Band        string    `json:"band,omitempty"`
	GroupKey    string    `json:"group_key,omitempty"`
	LastUpdated time.Time `json:"last_updated"`
}

type TitlesResponse struct {
	Titles []TitleResponse `json:"titles"`
}

func NewTitlesResponse(sheetGroups []firestore.SheetGroup) TitlesResponse {
	titles := make([]TitleResponse, len(sheetGroups))
	for i, sg := range sheetGroups {
		titles[i] = TitleResponse{
			Title:       sg.Title,
			Band:        sg.Band,
			GroupKey:    sg.GroupKey,
			LastUpdated: sg.LastUpdated,
		}
	}
	return TitlesResponse{Titles: titles}
}

func NewRouter(sheets firestore.SheetStore, events firestore.EventStore, tokenVerifier bandauth.TokenVerifier) http.Handler {
	r := chi.NewRouter()

	r.Use(corsMiddleware)
	r.Use(middleware.RealIP)
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
	r.Use(middleware.Timeout(5 * time.Second))

	r.Get("/", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("I am working!"))
	})

	r.Get("/api/bands", func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Fields(r.Header.Get("Authorization"))
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		if tokenVerifier == nil {
			http.Error(w, "Authentication unavailable", http.StatusServiceUnavailable)
			return
		}

		identity, err := tokenVerifier.VerifyToken(r.Context(), parts[1])
		if err != nil || identity == nil {
			http.Error(w, "Unauthorized identity", http.StatusUnauthorized)
			return
		}

		bands := identity.Bands
		if bands == nil {
			bands = []bandauth.Band{}
		}

		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "private, no-store")
		json.NewEncoder(w).Encode(bands)
	})

	r.Route("/api/bands/{bandId}", func(r chi.Router) {
		r.Get("/titles", func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("If-None-Match") != "" {
				etag, err := sheets.GetEtag(chi.URLParam(r, "bandId"))
				if err != nil {
					http.Error(w, "Failed to retrieve etag: "+err.Error(), http.StatusInternalServerError)
					return
				}
				if r.Header.Get("If-None-Match") == etag {
					w.WriteHeader(http.StatusNotModified)
					return
				}
			}
			titles, err := sheets.GetAllTitles(chi.URLParam(r, "bandId"))

			if err != nil {
				http.Error(w, "Failed to retrieve titles: "+err.Error(), http.StatusInternalServerError)
				return
			}

			titleResponse := NewTitlesResponse(titles)
			w.Header().Set("ETag", firestore.CalculateEtag(titles))
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "max-age=60")
			json.NewEncoder(w).Encode(titleResponse)
		})

		r.Route("/sheets", func(r chi.Router) {
			r.Get("/", func(w http.ResponseWriter, r *http.Request) {
				options := ParseSheetOptions(r.URL.Query())
				result, err := sheets.SearchByGroupKeys(options.GroupKeys, chi.URLParam(r, "bandId"))
				if err != nil {
					http.Error(w, "Failed to retrieve sheets: "+err.Error(), http.StatusInternalServerError)
					return
				}
				sheetJson, err := json.Marshal(result)
				if err != nil {
					http.Error(w, "Failed to marshal sheets: "+err.Error(), http.StatusInternalServerError)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				w.Write(sheetJson)
			})
			r.Get("/{groupKey}", func(w http.ResponseWriter, r *http.Request) {
				groupKey := chi.URLParam(r, "groupKey")
				result, err := sheets.SearchByGroupKeys([]string{groupKey}, chi.URLParam(r, "bandId"))
				if err != nil {
					http.Error(w, "Failed to retrieve sheet: "+err.Error(), http.StatusInternalServerError)
					return
				}
				if len(result) == 0 {
					http.Error(w, "Sheet not found", http.StatusNotFound)
					return
				}
				sheetJson, err := json.Marshal(result)
				if err != nil {
					http.Error(w, "Failed to marshal sheet: "+err.Error(), http.StatusInternalServerError)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				w.Write(sheetJson)
			})
			r.Post("/query", func(w http.ResponseWriter, r *http.Request) {
				var query SheetQueryRequest
				if err := json.NewDecoder(r.Body).Decode(&query); err != nil {
					http.Error(w, "Invalid request body: "+err.Error(), http.StatusBadRequest)
					return
				}
				result, err := sheets.SearchByGroupKeys(query.GroupKeys, chi.URLParam(r, "bandId"))
				if err != nil {
					http.Error(w, "Failed to search sheets: "+err.Error(), http.StatusInternalServerError)
					return
				}
				sheetJson, err := json.Marshal(result)
				if err != nil {
					http.Error(w, "Failed to marshal sheets: "+err.Error(), http.StatusInternalServerError)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				w.Write(sheetJson)
			})
		})

		r.Route("/events", func(r chi.Router) {
			r.Get("/", func(w http.ResponseWriter, r *http.Request) {
				options, err := ParseEventOptions(r.URL.Query())
				if err != nil {
					http.Error(w, "Invalid query params: "+err.Error(), http.StatusBadRequest)
					return
				}

				var result []firestore.Event
				if len(options.IDs) > 0 {
					result, err = events.GetEventDetails(chi.URLParam(r, "bandId"), options.IDs)
				} else {
					result, err = events.GetShortEventsWithPagination(chi.URLParam(r, "bandId"), options.StartAfterID, options.Limit)
				}
				if err != nil {
					http.Error(w, "Failed to retrieve events: "+err.Error(), http.StatusInternalServerError)
					return
				}
				eventJson, err := json.Marshal(result)
				if err != nil {
					http.Error(w, "Failed to marshal events: "+err.Error(), http.StatusInternalServerError)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				w.Write(eventJson)
			})
			r.Post("/query", func(w http.ResponseWriter, r *http.Request) {
				var query EventQueryRequest
				if err := json.NewDecoder(r.Body).Decode(&query); err != nil {
					http.Error(w, "Invalid request body: "+err.Error(), http.StatusBadRequest)
					return
				}
				result, err := events.GetEventDetails(chi.URLParam(r, "bandId"), query.IDs)
				if err != nil {
					http.Error(w, "Failed to retrieve events: "+err.Error(), http.StatusInternalServerError)
					return
				}
				eventJson, err := json.Marshal(result)
				if err != nil {
					http.Error(w, "Failed to marshal events: "+err.Error(), http.StatusInternalServerError)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				w.Write(eventJson)
			})
			r.Post("/", func(w http.ResponseWriter, r *http.Request) {
				var event firestore.Event
				if err := json.NewDecoder(r.Body).Decode(&event); err != nil {
					http.Error(w, "Invalid event data: "+err.Error(), http.StatusBadRequest)
					return
				}
				if err := events.AddEvent(&event, chi.URLParam(r, "bandId")); err != nil {
					http.Error(w, "Failed to add event: "+err.Error(), http.StatusInternalServerError)
					return
				}
				w.WriteHeader(http.StatusCreated)
			})
			r.Get("/{id}", func(w http.ResponseWriter, r *http.Request) {
				id := chi.URLParam(r, "id")
				events, err := events.GetEventDetails(chi.URLParam(r, "bandId"), []string{id})
				if err != nil {
					http.Error(w, "Failed to retrieve event details: "+err.Error(), http.StatusInternalServerError)
					return
				}
				if events == nil {
					http.Error(w, "Event not found", http.StatusNotFound)
					return
				}
				eventJson, err := json.Marshal(events[0])
				if err != nil {
					http.Error(w, "Failed to marshal event details: "+err.Error(), http.StatusInternalServerError)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				w.Write(eventJson)
			})
		})
	})

	return r
}
