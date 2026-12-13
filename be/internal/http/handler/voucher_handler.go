package handler

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"

	"rrnet/internal/auth"
	"rrnet/internal/service"

	"github.com/rs/zerolog/log"
)

type VoucherHandler struct {
	voucherService *service.VoucherService
}

func NewVoucherHandler(voucherService *service.VoucherService) *VoucherHandler {
	return &VoucherHandler{voucherService: voucherService}
}

// ========== Voucher Packages ==========

func (h *VoucherHandler) ListPackages(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := auth.GetTenantID(r.Context())
	if !ok {
		http.Error(w, `{"error":"No tenant context"}`, http.StatusBadRequest)
		return
	}

	activeOnly := r.URL.Query().Get("active") == "true"

	packages, err := h.voucherService.ListPackages(r.Context(), tenantID, activeOnly)
	if err != nil {
		http.Error(w, `{"error":"`+err.Error()+`"}`, http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"data":  packages,
		"total": len(packages),
	})
}

func (h *VoucherHandler) GetPackage(w http.ResponseWriter, r *http.Request) {
	idStr := getParam(r, "id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		http.Error(w, `{"error":"Invalid package ID"}`, http.StatusBadRequest)
		return
	}

	pkg, err := h.voucherService.GetPackage(r.Context(), id)
	if err != nil {
		http.Error(w, `{"error":"`+err.Error()+`"}`, http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(pkg)
}

func (h *VoucherHandler) CreatePackage(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := auth.GetTenantID(r.Context())
	if !ok {
		http.Error(w, `{"error":"No tenant context"}`, http.StatusBadRequest)
		return
	}

	var req service.CreateVoucherPackageRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error":"Invalid request body"}`, http.StatusBadRequest)
		return
	}

	if req.Name == "" || req.DownloadSpeed <= 0 || req.UploadSpeed <= 0 {
		http.Error(w, `{"error":"Name, download_speed and upload_speed are required"}`, http.StatusBadRequest)
		return
	}

	pkg, err := h.voucherService.CreatePackage(r.Context(), tenantID, req)
	if err != nil {
		http.Error(w, `{"error":"`+err.Error()+`"}`, http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(pkg)
}

func (h *VoucherHandler) UpdatePackage(w http.ResponseWriter, r *http.Request) {
	idStr := getParam(r, "id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		http.Error(w, `{"error":"Invalid package ID"}`, http.StatusBadRequest)
		return
	}

	var req service.UpdateVoucherPackageRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error":"Invalid request body"}`, http.StatusBadRequest)
		return
	}

	pkg, err := h.voucherService.UpdatePackage(r.Context(), id, req)
	if err != nil {
		http.Error(w, `{"error":"`+err.Error()+`"}`, http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(pkg)
}

func (h *VoucherHandler) DeletePackage(w http.ResponseWriter, r *http.Request) {
	idStr := getParam(r, "id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		http.Error(w, `{"error":"Invalid package ID"}`, http.StatusBadRequest)
		return
	}

	if err := h.voucherService.DeletePackage(r.Context(), id); err != nil {
		http.Error(w, `{"error":"`+err.Error()+`"}`, http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (h *VoucherHandler) SyncPackageToRouters(w http.ResponseWriter, r *http.Request) {
	idStr := getParam(r, "id")
	packageID, err := uuid.Parse(idStr)
	if err != nil {
		http.Error(w, `{"error":"Invalid package ID"}`, http.StatusBadRequest)
		return
	}

	var req struct {
		RouterIDs []uuid.UUID `json:"router_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error":"Invalid request body"}`, http.StatusBadRequest)
		return
	}

	if len(req.RouterIDs) == 0 {
		http.Error(w, `{"error":"router_ids is required"}`, http.StatusBadRequest)
		return
	}

	if err := h.voucherService.SyncPackageToRouters(r.Context(), packageID, req.RouterIDs); err != nil {
		http.Error(w, `{"error":"`+err.Error()+`"}`, http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"message": "Package synced successfully",
	})
}

// ========== Vouchers ==========

func (h *VoucherHandler) GenerateVouchers(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := auth.GetTenantID(r.Context())
	if !ok {
		http.Error(w, `{"error":"No tenant context"}`, http.StatusBadRequest)
		return
	}

	var req service.GenerateVouchersRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error":"Invalid request body"}`, http.StatusBadRequest)
		return
	}

	vouchers, err := h.voucherService.GenerateVouchers(r.Context(), tenantID, req)
	if err != nil {
		log.Error().Err(err).Interface("request", req).Msg("Handler: GenerateVouchers failed")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"data":  vouchers,
		"total": len(vouchers),
	})
}

func (h *VoucherHandler) ListVouchers(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := auth.GetTenantID(r.Context())
	if !ok {
		http.Error(w, `{"error":"No tenant context"}`, http.StatusBadRequest)
		return
	}

	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit == 0 {
		limit = 50
	}
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))

	status := r.URL.Query().Get("status")
	search := r.URL.Query().Get("search")

	vouchers, total, err := h.voucherService.ListVouchers(r.Context(), tenantID, limit, offset, status, search)
	if err != nil {
		http.Error(w, `{"error":"`+err.Error()+`"}`, http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"data":   vouchers,
		"total":  total,
		"limit":  limit,
		"offset": offset,
	})
}

func (h *VoucherHandler) ToggleVoucherStatus(w http.ResponseWriter, r *http.Request) {
	idStr := getParam(r, "id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		http.Error(w, `{"error":"Invalid voucher ID"}`, http.StatusBadRequest)
		return
	}

	voucher, err := h.voucherService.ToggleVoucherStatus(r.Context(), id)
	if err != nil {
		http.Error(w, `{"error":"`+err.Error()+`"}`, http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(voucher)
}

func (h *VoucherHandler) ToggleIsolate(w http.ResponseWriter, r *http.Request) {
	idStr := getParam(r, "id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		http.Error(w, `{"error":"Invalid voucher ID"}`, http.StatusBadRequest)
		return
	}

	voucher, err := h.voucherService.ToggleIsolate(r.Context(), id)
	if err != nil {
		http.Error(w, `{"error":"`+err.Error()+`"}`, http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(voucher)
}

func (h *VoucherHandler) UpdateVoucher(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := auth.GetTenantID(r.Context())
	if !ok {
		http.Error(w, `{"error":"No tenant context"}`, http.StatusBadRequest)
		return
	}

	idStr := getParam(r, "id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		http.Error(w, `{"error":"Invalid voucher ID"}`, http.StatusBadRequest)
		return
	}

	var req service.UpdateVoucherRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error":"Invalid request body"}`, http.StatusBadRequest)
		return
	}
	req.ID = id // Ensure ID from URL is used

	v, err := h.voucherService.UpdateVoucher(r.Context(), tenantID, req)
	if err != nil {
		http.Error(w, `{"error":"`+err.Error()+`"}`, http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func writeVoucherJSONError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func (h *VoucherHandler) DeleteVoucher(w http.ResponseWriter, r *http.Request) {
	idStr := getParam(r, "id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		log.Warn().Str("voucher_id", idStr).Msg("DeleteVoucher: invalid voucher ID")
		writeVoucherJSONError(w, http.StatusBadRequest, "Invalid voucher ID")
		return
	}

	if err := h.voucherService.DeleteVoucher(r.Context(), id); err != nil {
		log.Error().Err(err).Str("voucher_id", id.String()).Msg("DeleteVoucher failed")
		writeVoucherJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}

	log.Info().Str("voucher_id", id.String()).Msg("DeleteVoucher succeeded")
	w.WriteHeader(http.StatusNoContent)
}

func (h *VoucherHandler) DeleteBatch(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := auth.GetTenantID(r.Context())
	if !ok {
		log.Warn().Msg("DeleteBatch: missing tenant context")
		writeVoucherJSONError(w, http.StatusBadRequest, "No tenant context")
		return
	}

	batchIDStr := r.URL.Query().Get("batch_id")
	createdAtStr := r.URL.Query().Get("created_at")

	if batchIDStr == "" && createdAtStr == "" {
		log.Warn().Str("tenant_id", tenantID.String()).Msg("DeleteBatch: missing batch_id and created_at")
		writeVoucherJSONError(w, http.StatusBadRequest, "batch_id or created_at query param is required")
		return
	}

	// Priority 1: Check if batch_id is explicitly given OR if created_at is a UUID string
	targetUUIDStr := batchIDStr
	if targetUUIDStr == "" && createdAtStr != "" {
		if _, err := uuid.Parse(createdAtStr); err == nil {
			targetUUIDStr = createdAtStr
		}
	}

	if targetUUIDStr != "" {
		batchID, err := uuid.Parse(targetUUIDStr)
		if err != nil {
			log.Warn().Err(err).Str("tenant_id", tenantID.String()).Str("batch_id", targetUUIDStr).Msg("DeleteBatch: invalid batch_id UUID")
			writeVoucherJSONError(w, http.StatusBadRequest, "Invalid batch_id format")
			return
		}
		if err := h.voucherService.DeleteBatchByID(r.Context(), tenantID, batchID); err != nil {
			log.Error().Err(err).Str("tenant_id", tenantID.String()).Str("batch_id", batchID.String()).Msg("DeleteBatchByID failed")
			writeVoucherJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		log.Info().Str("tenant_id", tenantID.String()).Str("batch_id", batchID.String()).Msg("DeleteBatchByID succeeded")
		w.WriteHeader(http.StatusNoContent)
		return
	}

	// Priority 2: Fallback to parsing created_at timestamp string
	var createdAt time.Time
	var err error

	formats := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02T15:04:05.999999Z07:00",
		"2006-01-02T15:04:05Z07:00",
		"2006-01-02 15:04:05.999999Z07:00",
		"2006-01-02 15:04:05Z07:00",
		"2006-01-02T15:04:05.999999",
		"2006-01-02T15:04:05",
		"2006-01-02 15:04:05.999999",
		"2006-01-02 15:04:05",
	}

	for _, fmtStr := range formats {
		createdAt, err = time.Parse(fmtStr, createdAtStr)
		if err == nil {
			break
		}
	}

	if err != nil {
		log.Warn().Err(err).Str("tenant_id", tenantID.String()).Str("created_at", createdAtStr).Msg("DeleteBatch: invalid created_at format")
		writeVoucherJSONError(w, http.StatusBadRequest, "Invalid format for created_at: "+err.Error())
		return
	}

	if err := h.voucherService.DeleteBatch(r.Context(), tenantID, createdAt); err != nil {
		log.Error().Err(err).Str("tenant_id", tenantID.String()).Str("created_at", createdAtStr).Msg("DeleteBatch failed")
		writeVoucherJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}

	log.Info().Str("tenant_id", tenantID.String()).Str("created_at", createdAtStr).Msg("DeleteBatch succeeded")
	w.WriteHeader(http.StatusNoContent)
}
