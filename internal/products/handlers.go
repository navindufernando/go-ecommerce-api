package products

import (
	"errors"
	"net/http"
	"strconv"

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

func (h *handler) ListProducts(w http.ResponseWriter, r *http.Request) {
	after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))

	page, err := h.service.ListProducts(r.Context(), after, limit)
	if err != nil {
		json.WriteServerError(w, r, err)
		return
	}

	json.Write(w, http.StatusOK, page)
}

func (h *handler) GetProduct(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		json.WriteError(w, http.StatusNotFound, ErrProductNotFound.Error())
		return
	}

	product, err := h.service.GetProduct(r.Context(), id)
	if err != nil {
		h.writeError(w, r, err)
		return
	}

	json.Write(w, http.StatusOK, product)
}

func (h *handler) CreateProduct(w http.ResponseWriter, r *http.Request) {
	var params createProductParams
	if err := json.Read(w, r, &params); err != nil {
		json.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	product, err := h.service.CreateProduct(r.Context(), params)
	if err != nil {
		h.writeError(w, r, err)
		return
	}

	w.Header().Set("Location", "/v1/products/"+strconv.FormatInt(product.ID, 10))
	json.Write(w, http.StatusCreated, product)
}

func (h *handler) UpdateProduct(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		json.WriteError(w, http.StatusNotFound, ErrProductNotFound.Error())
		return
	}

	var params updateProductParams
	if err := json.Read(w, r, &params); err != nil {
		json.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	product, err := h.service.UpdateProduct(r.Context(), id, params)
	if err != nil {
		h.writeError(w, r, err)
		return
	}

	json.Write(w, http.StatusOK, product)
}

func (h *handler) ArchiveProduct(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		json.WriteError(w, http.StatusNotFound, ErrProductNotFound.Error())
		return
	}

	if err := h.service.ArchiveProduct(r.Context(), id); err != nil {
		h.writeError(w, r, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (h *handler) writeError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, ErrProductNotFound):
		json.WriteError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, ErrSKUTaken):
		json.WriteError(w, http.StatusConflict, err.Error())
	case errors.Is(err, ErrInvalidInput), errors.Is(err, ErrNothingToUpdate):
		json.WriteError(w, http.StatusBadRequest, err.Error())
	default:
		json.WriteServerError(w, r, err)
	}
}
