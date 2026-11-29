package http

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	pb "github.com/GrabIt-org/grabit-backend/gen/user"
)

// SubscriptionServiceClient — подмножество User Service клиента для подписок.
type SubscriptionServiceClient interface {
	ActivateSubscription(ctx context.Context, accessToken, plan string) (*pb.SubscriptionResponse, error)
}

// ─── Request / Response DTOs ─────────────────────────────────────────────────

// ActivateSubscriptionReq — тело запроса активации подписки.
type ActivateSubscriptionReq struct {
	Plan string `json:"plan" example:"monthly"` // weekly | monthly | quarterly | yearly
}

// SubscriptionResp — данные активной подписки.
type SubscriptionResp struct {
	SubscriptionTier      string  `json:"subscription_tier"                 example:"premium"`
	SubscriptionExpiresAt *string `json:"subscription_expires_at"           example:"2026-07-08T12:00:00Z"`
}

// ─── Handler ──────────────────────────────────────────────────────────────────

type SubscriptionHandler struct {
	log     *slog.Logger
	userSvc SubscriptionServiceClient
}

func NewSubscriptionHandler(log *slog.Logger, userSvc SubscriptionServiceClient) *SubscriptionHandler {
	return &SubscriptionHandler{log: log, userSvc: userSvc}
}

func (h *SubscriptionHandler) accessToken(r *http.Request) string {
	return strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
}

// ActivateSubscription godoc
// @Summary      Активировать подписку
// @Description  Активирует premium-подписку на выбранный срок. Планы: weekly (7д), monthly (30д), quarterly (90д), yearly (365д).
// @Tags         Subscriptions
// @Security     BearerAuth
// @Accept       json
// @Produce      json
// @Param        body  body      ActivateSubscriptionReq  true  "План подписки"
// @Success      200   {object}  APIResponse{data=SubscriptionResp}
// @Failure      400   {object}  ErrorResponse  "Неверный план"
// @Failure      401   {object}  ErrorResponse
// @Router       /web/subscriptions [post]
// @Router       /mobile/subscriptions [post]
func (h *SubscriptionHandler) ActivateSubscription(w http.ResponseWriter, r *http.Request) {
	log := h.log.With("request_id", RequestIDFromContext(r.Context()))

	var body ActivateSubscriptionReq
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	resp, err := h.userSvc.ActivateSubscription(ctx, h.accessToken(r), body.Plan)
	if err != nil {
		log.Error("ActivateSubscription failed", "error", err)
		writeGRPCError(w, err)
		return
	}

	result := SubscriptionResp{SubscriptionTier: resp.SubscriptionTier}
	if resp.SubscriptionExpiresAt != nil {
		s := resp.SubscriptionExpiresAt.AsTime().Format(time.RFC3339)
		result.SubscriptionExpiresAt = &s
	}
	writeSuccess(w, http.StatusOK, result)
}
