package auth

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	firebase "firebase.google.com/go/v4"
	firebaseauth "firebase.google.com/go/v4/auth"
)

type Band struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type Identity struct {
	UID   string
	Bands []Band
}

type TokenVerifier interface {
	VerifyToken(ctx context.Context, idToken string) (*Identity, error)
}

type FirebaseTokenVerifier struct {
	client *firebaseauth.Client
}

func NewFirebaseTokenVerifier(ctx context.Context, projectID string) (*FirebaseTokenVerifier, error) {
	app, err := firebase.NewApp(ctx, &firebase.Config{ProjectID: projectID})
	if err != nil {
		return nil, fmt.Errorf("initialize Firebase app: %w", err)
	}

	client, err := app.Auth(ctx)
	if err != nil {
		return nil, fmt.Errorf("initialize Firebase Auth client: %w", err)
	}

	return &FirebaseTokenVerifier{client: client}, nil
}

func (v *FirebaseTokenVerifier) VerifyToken(ctx context.Context, idToken string) (*Identity, error) {
	if v == nil || v.client == nil {
		return nil, fmt.Errorf("Firebase Auth client is not configured")
	}

	token, err := v.client.VerifyIDToken(ctx, idToken)
	if err != nil {
		return nil, fmt.Errorf("verify Firebase ID token: %w", err)
	}

	bands, err := bandsFromClaims(token.Claims)
	if err != nil {
		return nil, fmt.Errorf("parse bands custom claim: %w", err)
	}

	return &Identity{UID: token.UID, Bands: bands}, nil
}

func bandsFromClaims(claims map[string]interface{}) ([]Band, error) {
	claim, ok := claims["bands"]
	if !ok || claim == nil {
		return []Band{}, nil
	}

	encoded, err := json.Marshal(claim)
	if err != nil {
		return nil, fmt.Errorf("marshal bands claim: %w", err)
	}

	var bands []Band
	if err := json.Unmarshal(encoded, &bands); err != nil {
		return nil, fmt.Errorf("bands claim must be an array of band objects: %w", err)
	}
	if bands == nil {
		return []Band{}, nil
	}

	for i, band := range bands {
		if strings.TrimSpace(band.ID) == "" || strings.TrimSpace(band.Name) == "" {
			return nil, fmt.Errorf("band at index %d must include a non-empty id and name", i)
		}
	}

	return bands, nil
}
