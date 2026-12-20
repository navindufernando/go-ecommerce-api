package orders

import (
	"errors"
	"net/http"
	"strconv"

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

func (h *handler) PlaceOrder(w http.ResponseWriter, r *http.Request) {
	var params CreateOrderParams
	if err := json.Read(w, r, &params); err != nil {
		json.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	user := auth.UserFromContext(r.Context())
	order, replayed, err := h.service.PlaceOrder(r.Context(), user, params, r.Header.Get("Idempotency-Key"))
	if err != nil {
		h.writeError(w, r, err)
		return
	}

	w.Header().Set("Location", "/v1/orders/"+strconv.FormatInt(order.ID, 10))
	if replayed {
		w.Header().Set("Idempotent-Replayed", "true")
		json.Write(w, http.StatusOK, order)
		return
	}
	json.Write(w, http.StatusCreated, order)
}

func (h *handler) ListOrders(w http.ResponseWriter, r *http.Request) {
	before, _ := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))

	page, err := h.service.ListOrders(r.Context(), auth.UserFromContext(r.Context()), before, limit)
	if err != nil {
		json.WriteServerError(w, r, err)
		return
	}

	json.Write(w, http.StatusOK, page)
}

func (h *handler) GetOrder(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		json.WriteError(w, http.StatusNotFound, ErrOrderNotFound.Error())
		return
	}

	order, err := h.service.GetOrder(r.Context(), auth.UserFromContext(r.Context()), id)
	if err != nil {
		h.writeError(w, r, err)
		return
	}

	json.Write(w, http.StatusOK, order)
}

func (h *handler) CancelOrder(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		json.WriteError(w, http.StatusNotFound, ErrOrderNotFound.Error())
		return
	}

	order, err := h.service.CancelOrder(r.Context(), auth.UserFromContext(r.Context()), id)
	if err != nil {
		h.writeError(w, r, err)
		return
	}

	json.Write(w, http.StatusOK, order)
}

func (h *handler) UpdateStatus(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		json.WriteError(w, http.StatusNotFound, ErrOrderNotFound.Error())
		return
	}

	var params updateStatusParams
	if err := json.Read(w, r, &params); err != nil {
		json.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	order, err := h.service.UpdateStatus(r.Context(), id, params.Status)
	if err != nil {
		h.writeError(w, r, err)
		return
	}

	json.Write(w, http.StatusOK, order)
}

func (h *handler) writeError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, ErrOrderNotFound):
		json.WriteError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, ErrOutOfStock), errors.Is(err, ErrInvalidStatus):
		json.WriteError(w, http.StatusConflict, err.Error())
	case errors.Is(err, ErrProductNotFound), errors.Is(err, ErrMixedCurrency),
		errors.Is(err, ErrIdempotencyReused), errors.Is(err, ErrInvalidInput):
		json.WriteError(w, http.StatusUnprocessableEntity, err.Error())
	default:
		json.WriteServerError(w, r, err)
	}
}
