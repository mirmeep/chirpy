package main

import (
	"github.com/mirmeep/chirpy/internal/database"
	"github.com/mirmeep/chirpy/internal/auth"
	"fmt"
	"net/http"
	"time"
	"log"
	"sync/atomic"
	"encoding/json"
	"strings"
	_ "github.com/lib/pq"
	"github.com/joho/godotenv"
	"database/sql"
	"os"
	"github.com/google/uuid"
)

type apiConfig struct {
	fileserverHits atomic.Int32
	db *database.Queries
	platform string
	secret string
}

func main() {
	godotenv.Load()
	dbURL := os.Getenv("DB_URL")
	jwtSecret := os.Getenv("SECRET")

	db, err := sql.Open("postgres", dbURL)
	if err != nil {
		fmt.Println("could not open database: %w", err)
	}

	dbQueries := database.New(db)

	var apiCfg apiConfig

	apiCfg.platform = os.Getenv("PLATFORM")
	apiCfg.db = dbQueries
	apiCfg.secret = jwtSecret

	mux := http.NewServeMux()
	handler := http.FileServer(http.Dir("."))

	mux.Handle("/app/", http.StripPrefix("/app", apiCfg.middlewareMetricsInc(handler)))
	
	mux.HandleFunc("GET  	/admin/metrics", 		apiCfg.handlerMetrics)
	mux.HandleFunc("POST 	/admin/reset",   		apiCfg.handlerReset)
	mux.HandleFunc("GET  	/api/healthz", 			apiCfg.handlerHealthz)
	mux.HandleFunc("POST 	/api/users",			apiCfg.handlerUsers)
	mux.HandleFunc("POST 	/api/chirps",			apiCfg.handlerChirps)
	mux.HandleFunc("GET		/api/chirps",			apiCfg.handlerGetChirps)
	mux.HandleFunc("GET 	/api/chirps/{chirpID}",	apiCfg.handlerGetChirp)
	mux.HandleFunc("POST	/api/login",			apiCfg.handlerLogin)
	mux.HandleFunc("POST 	/api/refresh",			apiCfg.handlerRefresh)
	mux.HandleFunc("POST	/api/revoke",			apiCfg.handlerRevoke)

	srv := http.Server{
		Addr:         ":8080",
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 15 * time.Second,
		// Use CrossOriginProtection.Handler to block all non-safe cross-origin
		// browser requests to mux.
		Handler: http.NewCrossOriginProtection().Handler(mux),
	}

	log.Fatal(srv.ListenAndServe())
}

func (cfg *apiConfig) middlewareMetricsInc(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cfg.fileserverHits.Add(1)
		next.ServeHTTP(w, r)
	})
}

func(cfg *apiConfig) handlerRevoke(w http.ResponseWriter, r *http.Request) {
	refreshToken, err := auth.GetBearerToken(r.Header)
	if err != nil {
		log.Printf("Error getting bearer token: %s", err)
		w.WriteHeader(401)
		return		
	}

	err = cfg.db.RevokeRefreshToken(r.Context(), refreshToken)	
	if err != nil {
		log.Printf("Error revoking refresh token in the database: %s", err)
		w.WriteHeader(401)
		return
	}
	w.WriteHeader(204)
}

func(cfg *apiConfig) handlerRefresh(w http.ResponseWriter, r *http.Request) {
	refreshToken, err := auth.GetBearerToken(r.Header)
	if err != nil {
		log.Printf("Error getting bearer token: %s", err)
		w.WriteHeader(401)
		return		
	}

	user, err := cfg.db.GetUserByRefreshToken(r.Context(), refreshToken)
	if err != nil {
		log.Printf("Error getting refresh token: %s", err)
		w.WriteHeader(401)
		return		
	}	

	token, err := auth.MakeJWT(user.ID, cfg.secret, time.Hour)
	if err != nil {
		log.Printf("Error generating token: %s", err)
		w.WriteHeader(500)
		return
	}

	type returnToken struct {
		Token string `json:"token"`
	}

	respBody := returnToken{
		Token: token,
    }

	dat, err := json.Marshal(respBody)
	if err != nil {
		log.Printf("Error marshalling JSON: %s", err)
		w.WriteHeader(500)
		return
	}
    w.Header().Set("Content-Type", "application/json")
    w.WriteHeader(http.StatusOK)
    w.Write(dat)
}

func(cfg *apiConfig) handlerLogin(w http.ResponseWriter, r *http.Request) {
	type login struct{
		Password string `json:"password"`
		Email string `json:"email"`
	}	

	decoder := json.NewDecoder(r.Body)
	loginInfo := login{}
	err := decoder.Decode(&loginInfo)
	if err != nil {
		log.Printf("Error decoding parameters: %s", err)
		w.WriteHeader(500)
		return
	}

	user, err := cfg.db.GetUserByEmail(r.Context(), loginInfo.Email)

	match, err := auth.CheckPasswordHash(loginInfo.Password, user.HashedPassword)
	if err != nil || !match {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}

	token, err := auth.MakeJWT(user.ID, cfg.secret, time.Hour)
	if err != nil {
		log.Printf("Error generating token: %s", err)
		w.WriteHeader(500)
		return
	}

	refreshToken := auth.MakeRefreshToken()

	createdRefreshToken, err := cfg.db.CreateRefreshToken(r.Context(), database.CreateRefreshTokenParams{
		Token: refreshToken,
		UserID: user.ID,
		ExpiresAt: time.Now().UTC().AddDate(0, 0, 60),
		RevokedAt: sql.NullTime{Time: time.Now(), Valid: false},
	})

	type returnUser struct {
		ID string `json:"id"`
        CreatedAt time.Time `json:"created_at"`
		UpdatedAt time.Time `json:"updated_at"`
		Email string `json:"email"`
		Token string `json:"token"`
		Refresh_Token string `json:"refresh_token"`
    }
    respBody := returnUser{
		ID: user.ID.String(),
        CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
        Email: user.Email,
		Token: token,
		Refresh_Token: createdRefreshToken.Token,
    }
    dat, err := json.Marshal(respBody)
	if err != nil {
		log.Printf("Error marshalling JSON: %s", err)
		w.WriteHeader(500)
		return
	}
    w.Header().Set("Content-Type", "application/json")
    w.WriteHeader(http.StatusOK)
    w.Write(dat)
}

func(cfg *apiConfig) handlerGetChirp(w http.ResponseWriter, r *http.Request) {
	type returnChirp struct {
		ID uuid.UUID `json:"id"`
        CreatedAt time.Time `json:"created_at"`
		UpdatedAt time.Time `json:"updated_at"`
		Body string `json:"body"`
		UserID uuid.UUID `json:"user_id"`
	}
	
	id := r.PathValue("chirpID")

	parsedID, err := uuid.Parse(id)
	if err != nil {
		fmt.Printf("Could not parse ID to uuid: %s", err)
		w.WriteHeader(500)
		return
	}

	chirp, err := cfg.db.GetChirpById(r.Context(), parsedID)
	if err != nil {
		log.Printf("Could not find chirp: %s", err)
		w.WriteHeader(http.StatusNotFound)
		return	
	}

	respChirp := returnChirp{
		ID: chirp.ID,
		CreatedAt: chirp.CreatedAt,
		UpdatedAt: chirp.UpdatedAt,
		Body: chirp.Body,
		UserID: chirp.UserID,
	}

	data, err := json.Marshal(respChirp)
	if err != nil {
		log.Printf("Error marshalling JSON: %s", err)
		w.WriteHeader(500)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(200)
	w.Write(data)
}

func (cfg *apiConfig) handlerGetChirps(w http.ResponseWriter, r *http.Request) {
	type returnChirp struct {
		ID uuid.UUID `json:"id"`
        CreatedAt time.Time `json:"created_at"`
		UpdatedAt time.Time `json:"updated_at"`
		Body string `json:"body"`
		UserID uuid.UUID `json:"user_id"`
	}
	
	chirps, err := cfg.db.GetChirps(r.Context())
	if err != nil {
		log.Printf("Error getting chirps: %s", err)
		w.WriteHeader(500)
		return
	}

	returnChirps := []returnChirp{}
	for _, chirp := range chirps {
		respChirp := returnChirp{
			ID: chirp.ID,
			CreatedAt: chirp.CreatedAt,
			UpdatedAt: chirp.UpdatedAt,
			Body: chirp.Body,
			UserID: chirp.UserID,
		}
		returnChirps = append(returnChirps, respChirp)
	}

	data, err := json.Marshal(returnChirps)
	if err != nil {
		log.Printf("Error marshalling JSON: %s", err)
		w.WriteHeader(500)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(200)
	w.Write(data)
}

func (cfg *apiConfig) handlerChirps(w http.ResponseWriter, r *http.Request) {
	type message struct{
		Body string `json:"body"`
		UserID uuid.UUID `json:"user_id"`
	}

	token, err := auth.GetBearerToken(r.Header)
	if err != nil {
		log.Printf("Error getting bearer token: %s", err)
		w.WriteHeader(500)
		return		
	}

	validUUID, err := auth.ValidateJWT(token, cfg.secret)
	if err != nil {
		log.Printf("Token invalid: %s", err)
		w.WriteHeader(401)
		return		
	}

	type returnChirp struct {
		ID uuid.UUID `json:"id"`
        CreatedAt time.Time `json:"created_at"`
		UpdatedAt time.Time `json:"updated_at"`
		Body string `json:"body"`
		UserID uuid.UUID `json:"user_id"`
	}
	
	decoder := json.NewDecoder(r.Body)
	msg := message{}
	err = decoder.Decode(&msg)
	if err != nil {
		log.Printf("Error decoding parameters: %s", err)
		w.WriteHeader(500)
		return
	}

	bodyLength := len(msg.Body)
	cleaned := cleanMsg(msg.Body)

	if bodyLength > 140 {
		respondWithError(w, 400, "Chirp is too long")
		return
	} 

	createdChirp, err := cfg.db.CreateChirp(r.Context(), database.CreateChirpParams{
		Body: cleaned,
		UserID: validUUID,
	})

	if err != nil {
		log.Printf("Error creating chirp: %s", err)
		w.WriteHeader(500)
		return
	}

	respBody := returnChirp{
		ID: createdChirp.ID,
        CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
        Body: createdChirp.Body,
		UserID: createdChirp.UserID,
    }
    dat, err := json.Marshal(respBody)
	if err != nil {
			log.Printf("Error marshalling JSON: %s", err)
			w.WriteHeader(500)
			return
	}
    w.Header().Set("Content-Type", "application/json")
    w.WriteHeader(201)
    w.Write(dat)
}

func (cfg *apiConfig) handlerUsers(w http.ResponseWriter, r *http.Request) {
	type user struct{
		Password string `json:"password"`
		Email string `json:"email"`
	}	

	decoder := json.NewDecoder(r.Body)
    u := user{}
    err := decoder.Decode(&u)
    if err != nil {
		log.Printf("Error decoding parameters: %s", err)
		w.WriteHeader(500)
		return
    }

	hashedPassword, err := auth.HashPassword(u.Password)
	if err != nil {
		log.Printf("Error hashing password: %s", err)
	}

	createdUser, err := cfg.db.CreateUser(r.Context(), database.CreateUserParams{
		Email: u.Email,
		HashedPassword: hashedPassword,
	})
	if err != nil {
		log.Printf("Error creating user: %s", err)
		w.WriteHeader(500)
		return
	}

	type returnVals struct {
		ID string `json:"id"`
        CreatedAt time.Time `json:"created_at"`
		UpdatedAt time.Time `json:"updated_at"`
		Email string `json:"email"`
    }
    respBody := returnVals{
		ID: createdUser.ID.String(),
        CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
        Email: createdUser.Email,
    }
    dat, err := json.Marshal(respBody)
	if err != nil {
		log.Printf("Error marshalling JSON: %s", err)
		w.WriteHeader(500)
		return
	}
    w.Header().Set("Content-Type", "application/json")
    w.WriteHeader(201)
    w.Write(dat)
}

func (cfg *apiConfig) handlerMetrics(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(fmt.Sprintf("<html>"+
			"<body>" +
				"<h1>Welcome, Chirpy Admin</h1>" +
				"<p>Chirpy has been visited %d times!</p>" +
			"</body>" +
		"</html>", cfg.fileserverHits.Load())))
}

func (cfg *apiConfig) handlerReset(w http.ResponseWriter, r *http.Request) {
	if (cfg.platform != "dev") {
		w.WriteHeader(http.StatusForbidden)
		return
	}

	_, err := cfg.db.DeleteUsers(r.Context())
	if err != nil {
		log.Printf("Could not reset users database: %s", err)
		return
	}
	cfg.fileserverHits.Store(0)
	w.Header().Set("Hits", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(fmt.Sprintf("Hits: %v", cfg.fileserverHits.Load())))

}

func (cfg *apiConfig) handlerHealthz(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("OK"))
}

func cleanMsg(msg string) string {
	splitMsg := strings.Split(msg, " ")
	for i, word := range splitMsg {
		w := strings.ToLower(word)
		fmt.Println(w)
		if w == "kerfuffle" || w == "sharbert" || w == "fornax" {
			splitMsg[i] = "****"
			fmt.Println("hi")
		}
	}

	return strings.Join(splitMsg, " ")
}

func respondWithError(w http.ResponseWriter, code int, msg string) {
	type returnErr struct {
		Msg string `json:"error"`
	}

	respBody := returnErr{
		Msg: msg,
	}

	data, err := json.Marshal(respBody) 
	if err != nil {
		log.Printf("Error marshalling JSON: %s", err)
		w.WriteHeader(500)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	w.Write(data)
}

func respondWithJSON(w http.ResponseWriter, code int, cleanedBody string) {
	type returnVal struct {
		CleanedBody string `json:"cleaned_body"`
	}

	respBody := returnVal{
		CleanedBody: cleanedBody,
	}

	data, err := json.Marshal(respBody)
	if err != nil {
		log.Printf("Error marshalling JSON: %s", err)
		w.WriteHeader(500)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	w.Write(data)
}