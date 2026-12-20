package users

import (
	"errors"
	"net/http"

	"github.com/navindufernando/go-ecommerce-api/internal/auth"
	"github.com/navindufernando/go-ecommerce-api/internal/json"
)

type handler struct {
	service Service
}

func NewHandler(service Service) *handler {
	return &handler{
		service: service,
	}
}

func (h *handler) Register(w http.ResponseWriter, r *http.Request) {
	var params Credentials
	if err := json.Read(w, r, &params); err != nil {
		json.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	user, err := h.service.Register(r.Context(), params)
	if err != nil {
		h.writeError(w, r, err)
		return
	}

	json.Write(w, http.StatusCreated, toUserResponse(user))
}

func (h *handler) Login(w http.ResponseWriter, r *http.Request) {
	var params Credentials
	if err := json.Read(w, r, &params); err != nil {
		json.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	tokens, err := h.service.Login(r.Context(), params)
	if err != nil {
		h.writeError(w, r, err)
		return
	}

	w.Header().Set("Cache-Control", "no-store")
	json.Write(w, http.StatusOK, tokens)
}

func (h *handler) Refresh(w http.ResponseWriter, r *http.Request) {
	var params refreshParams
	if err := json.Read(w, r, &params); err != nil {
		json.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	tokens, err := h.service.Refresh(r.Context(), params.RefreshToken)
	if err != nil {
		h.writeError(w, r, err)
		return
	}

	w.Header().Set("Cache-Control", "no-store")
	json.Write(w, http.StatusOK, tokens)
}

func (h *handler) Logout(w http.ResponseWriter, r *http.Request) {
	var params logoutParams
	if err := json.Read(w, r, &params); err != nil {
		json.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	if err := h.service.Logout(r.Context(), params.RefreshToken, params.All); err != nil {
		json.WriteServerError(w, r, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (h *handler) Me(w http.ResponseWriter, r *http.Request) {
	user, err := h.service.GetUser(r.Context(), auth.UserFromContext(r.Context()).ID)
	if err != nil {
		json.WriteServerError(w, r, err)
		return
	}

	json.Write(w, http.StatusOK, toUserResponse(user))
}

func (h *handler) writeError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, ErrInvalidInput):
		json.WriteError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrEmailTaken):
		json.WriteError(w, http.StatusConflict, err.Error())
	case errors.Is(err, ErrInvalidCredentials), errors.Is(err, ErrInvalidToken):
		json.WriteError(w, http.StatusUnauthorized, err.Error())
	default:
		json.WriteServerError(w, r, err)
	}
}
