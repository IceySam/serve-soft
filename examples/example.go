package examples

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"sync/atomic"

	"github.com/icey-sam/servesoft/v2/db"
	"github.com/icey-sam/servesoft/v2/network"
)

var foods = map[int]string{
	0: "yam",
	1: "beans",
	2: "rice",
	3: "oil",
	4: "beef",
}
var resp network.Responses

func add(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		resp.RespondBadRequest(w, r, "Method not allowed")
	} else {
		f := &Food{}
		err := json.NewDecoder(r.Body).Decode(f)
		if err != nil {
			resp.RespondBadRequest(w, r, "Could not parse json data")
		} else if err := f.validate(); err != nil {
			resp.RespondBadRequest(w, r, err.Error())
		} else {
			foods[len(foods)] = f.Name
			resp.RespondCreated(w, r, f, f.Name)
		}
	}
}

func getOne(w http.ResponseWriter, r *http.Request) {
	idStr := r.PathValue("id")
	id, err := strconv.Atoi(idStr)

	if err != nil {
		resp.RespondBadRequest(w, r, err.Error())
	} else if id > -1 && id < len(foods) {
		data := foods[id]
		resp.RespondOk(w, r, data)
	} else {
		resp.RespondBadRequest(w, r, fmt.Sprintf("out of range: %d of %d", id, len(foods)))
	}
}

func getAll(w http.ResponseWriter, r *http.Request) {
	values := make([]string, 0, len(foods))
	for _, value := range foods {
		values = append(values, value)
	}

	data := make(map[string]any)
	data["foods"] = values
	resp.RespondOk(w, r, data)
}

func update(w http.ResponseWriter, r *http.Request) {
	idStr := r.PathValue("id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		resp.RespondBadRequest(w, r, err.Error())
	} else if r.Method != http.MethodPut {
		resp.RespondBadRequest(w, r, "Method not allowed")
	} else if id > -1 && id < len(foods) {
		f := &Food{}
		err := json.NewDecoder(r.Body).Decode(f)
		if err != nil {
			resp.RespondBadRequest(w, r, "Could not parse json data")
		} else if err := f.validate(); err != nil {
			resp.RespondBadRequest(w, r, err.Error())
		} else {
			foods[id] = f.Name
			resp.RespondUpdated(w, r)
		}
	} else {
		resp.RespondBadRequest(w, r, fmt.Sprintf("out of range: %d of %d", id, len(foods)))
	}
}

func login(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		resp.RespondBadRequest(w, r, "Method not allowed")
	} else {
		u := &User{}
		err := json.NewDecoder(r.Body).Decode(u)

		if err != nil {
			resp.RespondBadRequest(w, r, "Could not parse json data")
		} else if err := u.validate(); err != nil {
			resp.RespondBadRequest(w, r, err.Error())
		} else {
			dbUser := &User{} // query db user

			if dbUser.IsEnabled2FA {
				// Generate a temporary token valid for 5 minutes
				_, tempToken, err := network.GeneratePending2FAClaim(dbUser.Id, dbUser.Role, 300, "JWT_SECRET")
				if err != nil {
					resp.RespondInternalServerError(w, r, err.Error())
					return
				}

				// (Optional) Generate TOTP code or if sending via email, generate a random code and store in DB/Redis:
				// otpCode := generateRandomCode()
				// emailService.Send(user.Email, otpCode)

				resp.RespondOk(w, r, map[string]any{
					"requires_2fa": true,
					"temp_token":   tempToken,
				}, "Provide OTP to complete login")
				return
			}

			_, token, err := network.GenerateClaim(dbUser.Id, dbUser.FirstName, dbUser.OtherNames, dbUser.Role, 1800, "JWT_SECRET")
			if err != nil {
				resp.RespondInternalServerError(w, r, err.Error())
			} else {
				data := make(map[string]any)
				data["user"] = u
				data["token"] = token
				resp.RespondCreated(w, r, data, "Login successful")
			}
		}
	}
}

func verifyOtp(w http.ResponseWriter, r *http.Request) {
	claims, ok := network.ClaimsFromContext(r)
	if !ok {
		resp.RespondUnauthorized(w, r)
		return
	}

	// Read passcode from request body
	var req struct {
		Otp string `json:"otp"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		resp.RespondBadRequest(w, r, "Could not parse json data")
		return
	}

	// fetch db user
	user := User{}
	// fetch user secret from database using claims.UserId
	// userSecret := database.GetUserSecret(claims.UserId)
	userSecret := "secret"

	// validate OTP
	if req.Otp != userSecret { // use crypt match
		resp.RespondBadRequest(w, r, "Invalid OTP code")
		return
	}

	// OTP is valid! Now issue the final full token & session
	_, fullToken, err := network.GenerateClaim(claims.UserId, user.FirstName, user.OtherNames, claims.Role, 86400, "JWT_SECRET")
	if err != nil {
		resp.RespondInternalServerError(w, r)
		return
	}

	resp.RespondOk(w, r, map[string]string{
		"token": fullToken,
	}, "Login successful")
}

var migrationRunning atomic.Bool

func runMigrations(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		resp.RespondBadRequest(w, r, "Method not allowed")
		return
	}
	if !migrationRunning.CompareAndSwap(false, true) {
		resp.RespondBadRequest(w, r, "migration already in progress")
		return
	}

	go func() {
		defer migrationRunning.Store(false)

		u := &url.URL{
			Scheme:   "postgres",
			User:     url.UserPassword(os.Getenv("DB_USER"), os.Getenv("DB_PASSWORD")),
			Host:     fmt.Sprintf("%s:%s", os.Getenv("DB_HOST"), os.Getenv("DB_PG_PORT")),
			Path:     "/" + os.Getenv("DB_NAME"),
			RawQuery: "sslmode=disable",
		}
		conn, err := db.New("postgres", u.String())
		if err != nil {
			log.Printf("migration db connect error: %v", err)
			return
		}
		defer conn.Close()

		tenantConns := map[string]*sql.DB{
			"tenant_a": conn,
		}
		ctx := context.Background()

		id, results, err := db.MigrateSeveralDbs(
			ctx,
			conn,
			tenantConns,
			db.DialectPostgres, // fixed: matches the postgres connection
			"id",
			"db_schema_change",
			"./migrations",
			Users{}, Manufacturer{}, Car{},
		)
		if err != nil {
			log.Printf("migration error: %v", err)
			return
		}

		if id != "" {
			log.Printf("Generated migration: %s", id)
		} else {
			log.Println("No new schema changes detected; applying existing pending migrations.")
		}

		for _, res := range results {
			if res.Err != nil {
				log.Printf("[%s] FAILED: %v", res.Name, res.Err)
			} else {
				log.Printf("[%s] OK", res.Name)
			}
		}
	}()

	resp.RespondOk(w, r, nil, "process initiated")
}

func Setup(h *network.NetHandler) {
	// initiate responses
	resp = network.Responses{}

	// auth middleware
	// auth := h.Middlewares["auth"]

	h.Mux.HandleFunc("/auth/login", login)          // should be in auth package
	h.Mux.HandleFunc("/auth/verify-otp", verifyOtp) // should be in auth package
	h.Mux.HandleFunc("/migrate", runMigrations)  // should be in db package
	h.Mux.HandleFunc("/foods/add", add)
	h.Mux.HandleFunc("/foods/update/{id}", update)
	h.Mux.HandleFunc("/foods", network.ChainedMiddleware(getAll, h.Middlewares...))
	h.Mux.HandleFunc("/foods/{id}", getOne)

}
