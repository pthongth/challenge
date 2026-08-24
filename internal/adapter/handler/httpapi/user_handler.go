package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"backend-challenge/internal/core/domain"
	"backend-challenge/internal/core/port"
)

const maxBodyBytes = 1 << 20

type UserHandler struct {
	svc port.UserService
}

func NewUserHandler(svc port.UserService) *UserHandler {
	return &UserHandler{svc: svc}
}

type registerRequest struct {
	Name     string `json:"name"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type loginResponse struct {
	AccessToken string       `json:"access_token"`
	TokenType   string       `json:"token_type"`
	ExpiresAt   time.Time    `json:"expires_at"`
	User        userResponse `json:"user"`
}

type updateRequest struct {
	Name  *string `json:"name"`
	Email *string `json:"email"`
}

// @Summary	Register a new user
// @Tags		auth
// @Accept		json
// @Produce	json
// @Param		request	body		registerRequest	true	"user to create"
// @Success	201		{object}	userResponse
// @Failure	400		{object}	errorBody	"malformed JSON or validation failure"
// @Failure	409		{object}	errorBody	"email already exists"
// @Router		/api/v1/auth/register [post]
func (h *UserHandler) Register(w http.ResponseWriter, r *http.Request) {
	var req registerRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	user, err := h.svc.Register(r.Context(), port.RegisterInput(req))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, toUserResponse(user))
}

// @Summary	Login and obtain a JWT
// @Tags		auth
// @Accept		json
// @Produce	json
// @Param		request	body		loginRequest	true	"credentials"
// @Success	200		{object}	loginResponse
// @Failure	400		{object}	errorBody	"malformed JSON"
// @Failure	401		{object}	errorBody	"invalid email or password"
// @Router		/api/v1/auth/login [post]
func (h *UserHandler) Login(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	result, err := h.svc.Login(r.Context(), req.Email, req.Password)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, loginResponse{
		AccessToken: result.Token,
		TokenType:   "Bearer",
		ExpiresAt:   result.ExpiresAt,
		User:        toUserResponse(result.User),
	})
}

// @Summary	Create a user
// @Tags		users
// @Accept		json
// @Produce	json
// @Param		request	body		registerRequest	true	"user to create"
// @Success	201		{object}	userResponse
// @Failure	400		{object}	errorBody
// @Failure	401		{object}	errorBody
// @Failure	409		{object}	errorBody
// @Security	BearerAuth
// @Router		/api/v1/users [post]
func (h *UserHandler) Create(w http.ResponseWriter, r *http.Request) {
	h.Register(w, r)
}

// @Summary	Get a user by ID
// @Tags		users
// @Produce	json
// @Param		id	path		string	true	"user ID (24-char hex ObjectID)"
// @Success	200	{object}	userResponse
// @Failure	400	{object}	errorBody	"malformed ID"
// @Failure	401	{object}	errorBody
// @Failure	404	{object}	errorBody
// @Security	BearerAuth
// @Router		/api/v1/users/{id} [get]
func (h *UserHandler) Get(w http.ResponseWriter, r *http.Request) {
	user, err := h.svc.GetByID(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toUserResponse(user))
}

// @Summary	List all users
// @Tags		users
// @Produce	json
// @Success	200	{array}		userResponse
// @Failure	401	{object}	errorBody
// @Security	BearerAuth
// @Router		/api/v1/users [get]
func (h *UserHandler) List(w http.ResponseWriter, r *http.Request) {
	users, err := h.svc.List(r.Context())
	if err != nil {
		writeDomainError(w, err)
		return
	}
	out := make([]userResponse, 0, len(users))
	for i := range users {
		out = append(out, toUserResponse(&users[i]))
	}
	writeJSON(w, http.StatusOK, out)
}

// @Summary	Update a user's name and/or email
// @Tags		users
// @Accept		json
// @Produce	json
// @Param		id		path		string			true	"user ID (24-char hex ObjectID)"
// @Param		request	body		updateRequest	true	"fields to change"
// @Success	200		{object}	userResponse
// @Failure	400		{object}	errorBody
// @Failure	401		{object}	errorBody
// @Failure	404		{object}	errorBody
// @Failure	409		{object}	errorBody	"email already exists"
// @Security	BearerAuth
// @Router		/api/v1/users/{id} [patch]
// @Router		/api/v1/users/{id} [put]
func (h *UserHandler) Update(w http.ResponseWriter, r *http.Request) {
	var req updateRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	user, err := h.svc.Update(r.Context(), r.PathValue("id"), domain.UserUpdate(req))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toUserResponse(user))
}

// @Summary	Delete a user
// @Tags		users
// @Param		id	path	string	true	"user ID (24-char hex ObjectID)"
// @Success	204	"No Content"
// @Failure	400	{object}	errorBody
// @Failure	401	{object}	errorBody
// @Failure	404	{object}	errorBody
// @Security	BearerAuth
// @Router		/api/v1/users/{id} [delete]
func (h *UserHandler) Delete(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.Delete(r.Context(), r.PathValue("id")); err != nil {
		writeDomainError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return false
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid JSON body: unexpected trailing data")
		return false
	}
	return true
}
