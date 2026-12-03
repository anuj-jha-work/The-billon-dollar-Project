package api

import (
	"context"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type clerkClaims struct {
	Email string `json:"email"`
	jwt.RegisteredClaims
}

type clerkVerifier struct {
	jwksURL string
	issuer  string
	client  *http.Client
	mu      sync.RWMutex
	keys    map[string]*rsa.PublicKey
}

type jwksResponse struct {
	Keys []struct {
		Kid string   `json:"kid"`
		Kty string   `json:"kty"`
		Use string   `json:"use"`
		Alg string   `json:"alg"`
		X5C []string `json:"x5c"`
		N   string   `json:"n"`
		E   string   `json:"e"`
	} `json:"keys"`
}

func newClerkVerifier(jwksURL, issuer string) *clerkVerifier {
	return &clerkVerifier{
		jwksURL: jwksURL,
		issuer:  issuer,
		client:  &http.Client{Timeout: 5 * time.Second},
		keys:    make(map[string]*rsa.PublicKey),
	}
}

func (v *clerkVerifier) verify(ctx context.Context, tokenString string) (*clerkClaims, error) {
	claims := &clerkClaims{}
	options := []jwt.ParserOption{jwt.WithValidMethods([]string{"RS256"})}
	if v.issuer != "" {
		options = append(options, jwt.WithIssuer(v.issuer))
	}

	token, err := jwt.ParseWithClaims(tokenString, claims, func(token *jwt.Token) (any, error) {
		kid, ok := token.Header["kid"].(string)
		if !ok || kid == "" {
			return nil, fmt.Errorf("token has no signing key id")
		}
		key, err := v.publicKey(ctx, kid)
		if err != nil {
			return nil, err
		}
		return key, nil
	}, options...)
	if err != nil {
		return nil, fmt.Errorf("verify clerk session token: %w", err)
	}
	if !token.Valid || claims.Subject == "" {
		return nil, fmt.Errorf("invalid clerk session token")
	}
	if claims.ExpiresAt == nil || claims.ExpiresAt.Time.Before(time.Now()) {
		return nil, fmt.Errorf("clerk session token has no valid expiration")
	}
	return claims, nil
}

func (v *clerkVerifier) publicKey(ctx context.Context, kid string) (*rsa.PublicKey, error) {
	v.mu.RLock()
	key := v.keys[kid]
	v.mu.RUnlock()
	if key != nil {
		return key, nil
	}
	if v.jwksURL == "" {
		return nil, fmt.Errorf("CLERK_JWKS_URL is not configured")
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, v.jwksURL, nil)
	if err != nil {
		return nil, fmt.Errorf("create clerk jwks request: %w", err)
	}
	response, err := v.client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("fetch clerk jwks: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("clerk jwks returned status %d", response.StatusCode)
	}

	var document jwksResponse
	if err := json.NewDecoder(response.Body).Decode(&document); err != nil {
		return nil, fmt.Errorf("decode clerk jwks: %w", err)
	}
	keys := make(map[string]*rsa.PublicKey, len(document.Keys))
	for _, jwk := range document.Keys {
		if jwk.Kid == "" || jwk.Kty != "RSA" || (jwk.Use != "" && jwk.Use != "sig") {
			continue
		}
		publicKey, err := jwkRSAPublicKey(jwk.X5C, jwk.N, jwk.E)
		if err != nil {
			return nil, fmt.Errorf("decode clerk signing key %q: %w", jwk.Kid, err)
		}
		keys[jwk.Kid] = publicKey
	}
	v.mu.Lock()
	v.keys = keys
	key = v.keys[kid]
	v.mu.Unlock()
	if key == nil {
		return nil, fmt.Errorf("clerk signing key %q was not found", kid)
	}
	return key, nil
}

func jwkRSAPublicKey(certificates []string, modulus, exponent string) (*rsa.PublicKey, error) {
	if len(certificates) > 0 {
		der, err := base64.StdEncoding.DecodeString(certificates[0])
		if err != nil {
			return nil, fmt.Errorf("decode certificate: %w", err)
		}
		certificate, err := x509.ParseCertificate(der)
		if err != nil {
			return nil, fmt.Errorf("parse certificate: %w", err)
		}
		publicKey, ok := certificate.PublicKey.(*rsa.PublicKey)
		if !ok {
			return nil, fmt.Errorf("certificate key is not RSA")
		}
		return publicKey, nil
	}

	nBytes, err := base64.RawURLEncoding.DecodeString(modulus)
	if err != nil {
		return nil, fmt.Errorf("decode modulus: %w", err)
	}
	eBytes, err := base64.RawURLEncoding.DecodeString(exponent)
	if err != nil || len(eBytes) == 0 || len(eBytes) > 4 {
		return nil, fmt.Errorf("invalid exponent")
	}
	exponentValue := 0
	for _, value := range eBytes {
		exponentValue = exponentValue<<8 | int(value)
	}
	if exponentValue < 3 {
		return nil, fmt.Errorf("invalid exponent")
	}
	return &rsa.PublicKey{N: new(big.Int).SetBytes(nBytes), E: exponentValue}, nil
}

type contextKey string

const userIDContextKey contextKey = "invoice_chaser_user_id"

func userIDFromContext(ctx context.Context) string {
	userID, _ := ctx.Value(userIDContextKey).(string)
	return userID
}

func (s *Server) requireUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.verifier == nil || s.clerkSecretKey == "" {
			writeError(w, http.StatusServiceUnavailable, "auth_not_configured", "Authentication is not configured.")
			return
		}
		header := r.Header.Get("Authorization")
		if !strings.HasPrefix(header, "Bearer ") {
			writeError(w, http.StatusUnauthorized, "unauthorized", "A valid bearer token is required.")
			return
		}
		claims, err := s.verifier.verify(r.Context(), strings.TrimPrefix(header, "Bearer "))
		if err != nil {
			writeError(w, http.StatusUnauthorized, "unauthorized", "The session token is invalid or expired.")
			return
		}
		userID, err := s.getOrCreateUser(r.Context(), claims)
		if err != nil {
			var databaseError *pgconn.PgError
			if errors.As(err, &databaseError) {
				log.Printf("account provisioning failed: PostgreSQL SQLSTATE=%s", databaseError.Code)
			} else {
				log.Printf("account provisioning failed: error type=%T", err)
			}
			writeError(w, http.StatusInternalServerError, "user_lookup_failed", "Unable to load your account.")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userIDContextKey, userID)))
	})
}

func (s *Server) getOrCreateUser(ctx context.Context, claims *clerkClaims) (string, error) {
	var userID string
	err := s.db.QueryRow(ctx, "SELECT id::text FROM users WHERE auth_provider_id = $1", claims.Subject).Scan(&userID)
	if err == nil {
		return userID, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", fmt.Errorf("lookup user: %w", err)
	}

	email := claims.Email
	if email == "" {
		email, err = s.fetchClerkEmail(ctx, claims.Subject)
		if err != nil {
			return "", err
		}
	}
	err = s.db.QueryRow(ctx, `
INSERT INTO users (auth_provider_id, email, reply_to_email)
VALUES ($1, $2, $2)
ON CONFLICT (auth_provider_id) DO UPDATE SET updated_at = NOW()
RETURNING id::text`, claims.Subject, email).Scan(&userID)
	if err != nil {
		return "", fmt.Errorf("create user: %w", err)
	}
	return userID, nil
}

func (s *Server) fetchClerkEmail(ctx context.Context, clerkUserID string) (string, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.clerk.com/v1/users/"+url.PathEscape(clerkUserID), nil)
	if err != nil {
		return "", fmt.Errorf("create clerk user request: %w", err)
	}
	request.Header.Set("Authorization", "Bearer "+s.clerkSecretKey)
	response, err := s.clerkClient.Do(request)
	if err != nil {
		return "", fmt.Errorf("fetch clerk user: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		log.Printf("Clerk account lookup failed: HTTP %d", response.StatusCode)
		return "", fmt.Errorf("clerk user endpoint returned status %d", response.StatusCode)
	}

	var clerkUser struct {
		PrimaryEmailAddressID string `json:"primary_email_address_id"`
		EmailAddresses        []struct {
			ID    string `json:"id"`
			Email string `json:"email_address"`
		} `json:"email_addresses"`
	}
	if err := json.NewDecoder(response.Body).Decode(&clerkUser); err != nil {
		return "", fmt.Errorf("decode clerk user: %w", err)
	}
	for _, address := range clerkUser.EmailAddresses {
		if address.ID == clerkUser.PrimaryEmailAddressID && address.Email != "" {
			return address.Email, nil
		}
	}
	return "", fmt.Errorf("clerk user has no primary email address")
}

