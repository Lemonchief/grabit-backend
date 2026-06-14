package http

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"sync"
	"time"

	pb "github.com/GrabIt-org/grabit-backend/gen/chat"
	"github.com/gorilla/websocket"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const (
	wsPingInterval = 30 * time.Second
	wsPongWait     = 60 * time.Second
)

var wsUpgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	CheckOrigin:     func(r *http.Request) bool { return true },
}

// ─── ChatClient interface ─────────────────────────────────────────────────────

type ChatClient interface {
	GetOrCreateConversation(ctx context.Context, token string, req *pb.GetOrCreateConversationRequest) (*pb.ConversationResponse, error)
	AttachBooking(ctx context.Context, token string, req *pb.AttachBookingRequest) (*pb.ConversationResponse, error)
	GetConversations(ctx context.Context, token string, req *pb.GetConversationsRequest) (*pb.GetConversationsResponse, error)
	GetUnreadCount(ctx context.Context, token string) (*pb.GetUnreadCountResponse, error)
	GetMessages(ctx context.Context, token string, req *pb.GetMessagesRequest) (*pb.GetMessagesResponse, error)
	SendMessage(ctx context.Context, token string, req *pb.SendMessageRequest) (*pb.MessageResponse, error)
	StreamMessages(ctx context.Context, token string, req *pb.StreamMessagesRequest) (pb.ChatService_StreamMessagesClient, error)
	MarkRead(ctx context.Context, token string, req *pb.MarkReadRequest) (*pb.MarkReadResponse, error)
	DeleteMessage(ctx context.Context, token string, req *pb.DeleteMessageRequest) error
	EditMessage(ctx context.Context, token string, req *pb.EditMessageRequest) (*pb.MessageResponse, error)
	NotifyTyping(ctx context.Context, token string, req *pb.NotifyTypingRequest) error
	BlockUser(ctx context.Context, token string, req *pb.BlockUserRequest) error
	UnblockUser(ctx context.Context, token string, req *pb.UnblockUserRequest) error
	GetBlockedUsers(ctx context.Context, token string) (*pb.GetBlockedUsersResponse, error)
	MuteConversation(ctx context.Context, token string, req *pb.MuteConversationRequest) error
	UnmuteConversation(ctx context.Context, token string, req *pb.UnmuteConversationRequest) error
}

// ─── Handler ──────────────────────────────────────────────────────────────────

type ChatHandler struct {
	log  *slog.Logger
	chat ChatClient
	rent RentClient
	user UserServiceClient
}

func NewChatHandler(log *slog.Logger, chat ChatClient, rent RentClient, user UserServiceClient) *ChatHandler {
	return &ChatHandler{log: log, chat: chat, rent: rent, user: user}
}

// ─── Enriched response ────────────────────────────────────────────────────────

type ConversationResp struct {
	*pb.ConversationResponse
	ListingCoverURL string `json:"listing_cover_url"`
	ListingDeleted  bool   `json:"listing_deleted"`
	OtherUsername   string `json:"other_username"`
	OtherAvatarURL  string `json:"other_avatar_url"`
}

// enrichConversation параллельно обогащает один диалог данными из Rent и User сервисов.
func (h *ChatHandler) enrichConversation(ctx context.Context, conv *pb.ConversationResponse, callerID string) ConversationResp {
	resp := ConversationResp{ConversationResponse: conv}
	var wg sync.WaitGroup

	wg.Add(2)

	go func() {
		defer wg.Done()
		listing, err := h.rent.GetListing(ctx, conv.ListingId, "ru")
		if err != nil {
			resp.ListingDeleted = true
			if resp.ConversationResponse.ListingTitle == "" {
				resp.ConversationResponse.ListingTitle = "Объявление удалено"
			}
			return
		}
		for _, m := range listing.Media {
			if m.MediaType == "photo" {
				resp.ListingCoverURL = m.Url
				break
			}
		}
	}()

	go func() {
		defer wg.Done()
		h.fetchOtherProfile(ctx, conv, callerID, &resp)
	}()

	wg.Wait()
	return resp
}

// enrichConversationWithListing используется когда листинг уже загружен (GetOrCreateConversation).
func (h *ChatHandler) enrichConversationWithListing(ctx context.Context, conv *pb.ConversationResponse, callerID, coverURL string) ConversationResp {
	resp := ConversationResp{ConversationResponse: conv, ListingCoverURL: coverURL}
	h.fetchOtherProfile(ctx, conv, callerID, &resp)
	return resp
}

func (h *ChatHandler) fetchOtherProfile(ctx context.Context, conv *pb.ConversationResponse, callerID string, resp *ConversationResp) {
	if h.user == nil {
		return
	}
	otherID := conv.OwnerId
	if conv.OwnerId == callerID {
		otherID = conv.RenterId
	}
	if otherID == "" {
		return
	}
	profile, err := h.user.GetUserProfileByID(ctx, otherID)
	if err != nil {
		return
	}
	resp.OtherUsername = profile.Username
	if profile.AvatarUrl != nil {
		resp.OtherAvatarURL = *profile.AvatarUrl
	}
}

// ─── Response DTOs ────────────────────────────────────────────────────────────

// MessageResp — BFF-уровень ответа для одного сообщения.
// Используем строковые даты (RFC3339) вместо proto-объектов {seconds, nanos}.
type MessageResp struct {
	MessageID      string  `json:"message_id"`
	ConversationID string  `json:"conversation_id"`
	SenderID       string  `json:"sender_id"`
	MessageType    int32   `json:"message_type"` // 0=text, 1=system
	EventType      *string `json:"event_type"`   // для system: booking_created и т.д.; null для text-сообщений
	Content        string  `json:"content"`
	ReferenceID    *string `json:"reference_id"` // для system: booking_id; null для text-сообщений
	IsDeleted      bool    `json:"is_deleted"`
	IsEdited       bool    `json:"is_edited"`
	SentAt         string  `json:"sent_at"`
	ReadAt         *string `json:"read_at"` // null = непрочитано, string = прочитано
	EditedAt       *string `json:"edited_at"`
}

// wsEventResp — WS-событие с нормальными датами.
type wsEventResp struct {
	Kind    string       `json:"kind"` // "message", "system", "typing"
	Message *MessageResp `json:"message"`
}

func protoEventToResp(e *pb.MessageEvent) wsEventResp {
	kindMap := map[pb.MessageEvent_EventKind]string{
		pb.MessageEvent_KIND_MESSAGE: "message",
		pb.MessageEvent_KIND_SYSTEM:  "system",
		pb.MessageEvent_KIND_TYPING:  "typing",
	}
	resp := wsEventResp{Kind: kindMap[e.Kind]}
	if e.Message != nil {
		m := protoMsgToResp(e.Message)
		resp.Message = &m
	}
	return resp
}

func protoMsgToResp(m *pb.MessageResponse) MessageResp {
	r := MessageResp{
		MessageID:      m.MessageId,
		ConversationID: m.ConversationId,
		SenderID:       m.SenderId,
		MessageType:    int32(m.MessageType),
		Content:        m.Content,
		IsDeleted:      m.IsDeleted,
		IsEdited:       m.IsEdited,
	}
	if m.EventType != "" {
		et := m.EventType
		r.EventType = &et
	}
	if m.ReferenceId != "" {
		ref := m.ReferenceId
		r.ReferenceID = &ref
	}
	if m.SentAt != nil {
		t := m.SentAt.AsTime().UTC().Format(time.RFC3339)
		r.SentAt = t
	}
	if m.ReadAt != nil {
		t := m.ReadAt.AsTime().UTC().Format(time.RFC3339)
		r.ReadAt = &t
	}
	if m.EditedAt != nil {
		t := m.EditedAt.AsTime().UTC().Format(time.RFC3339)
		r.EditedAt = &t
	}
	return r
}

// ─── Request DTOs ─────────────────────────────────────────────────────────────

type CreateConversationReq struct {
	ListingID string `json:"listing_id"`
}

type SendMessageReq struct {
	Content string `json:"content"`
}

type EditMessageReq struct {
	Content string `json:"content"`
}

type MarkReadReq struct {
	LastMessageID string `json:"last_message_id"`
}

type BlockUserReq struct {
	UserID string `json:"user_id"`
}

type wsClientMsg struct {
	Type    string `json:"type"`    // "message" | "typing"
	Content string `json:"content"` // only for "message"
}

// ─── Conversation endpoints ───────────────────────────────────────────────────

// @Summary      Создать или получить диалог по объявлению
// @Tags         Chat
// @Security     BearerAuth
// @Accept       json
// @Produce      json
// @Param        body  body  CreateConversationReq  true  "listing_id объявления"
// @Success      200  {object}  APIResponse{data=object}
// @Failure      400  {object}  ErrorResponse
// @Failure      401  {object}  ErrorResponse
// @Failure      403  {object}  ErrorResponse  "арендодатель не может открыть чат со своим объявлением"
// @Failure      404  {object}  ErrorResponse
// @Router       /web/chat/conversations [post]
// @Router       /mobile/chat/conversations [post]
func (h *ChatHandler) GetOrCreateConversation(w http.ResponseWriter, r *http.Request) {
	token := tokenFromRequest(r)
	var req CreateConversationReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.ListingID == "" {
		writeError(w, http.StatusBadRequest, "listing_id required")
		return
	}

	listing, err := h.rent.GetListing(r.Context(), req.ListingID, "ru")
	if err != nil {
		writeChatGRPCError(w, err)
		return
	}

	conv, err := h.chat.GetOrCreateConversation(r.Context(), token, &pb.GetOrCreateConversationRequest{
		ListingId:    req.ListingID,
		OwnerId:      listing.OwnerId,
		ListingTitle: listing.Title,
	})
	if err != nil {
		writeChatGRPCError(w, err)
		return
	}
	callerID := InternalUserIDFromCtx(r.Context())
	var coverURL string
	for _, m := range listing.Media {
		if m.MediaType == "photo" {
			coverURL = m.Url
			break
		}
	}
	enriched := h.enrichConversationWithListing(r.Context(), conv, callerID, coverURL)
	writeSuccess(w, http.StatusOK, enriched)
}

// @Summary      Список диалогов пользователя
// @Tags         Chat
// @Security     BearerAuth
// @Produce      json
// @Param        page        query  int     false  "Страница (по умолчанию 1)"
// @Param        page_size   query  int     false  "Размер страницы (по умолчанию 20)"
// @Param        listing_id  query  string  false  "Фильтр по объявлению (для владельца)"
// @Success      200  {object}  APIResponse{data=object{items=[]object,has_more=bool}}
// @Failure      401  {object}  ErrorResponse
// @Router       /web/chat/conversations [get]
// @Router       /mobile/chat/conversations [get]
func (h *ChatHandler) GetConversations(w http.ResponseWriter, r *http.Request) {
	token := tokenFromRequest(r)
	q := r.URL.Query()
	page := parseIntQ(q.Get("page"), 1)
	pageSize := parseIntQ(q.Get("page_size"), 20)

	grpcReq := &pb.GetConversationsRequest{Page: page, PageSize: pageSize}
	if lid := q.Get("listing_id"); lid != "" {
		grpcReq.ListingId = &lid
	}

	resp, err := h.chat.GetConversations(r.Context(), token, grpcReq)
	if err != nil {
		writeChatGRPCError(w, err)
		return
	}

	callerID := InternalUserIDFromCtx(r.Context())
	enriched := make([]ConversationResp, len(resp.Items))
	var wg sync.WaitGroup
	for i, conv := range resp.Items {
		wg.Add(1)
		go func(idx int, c *pb.ConversationResponse) {
			defer wg.Done()
			enriched[idx] = h.enrichConversation(r.Context(), c, callerID)
		}(i, conv)
	}
	wg.Wait()

	writeSuccess(w, http.StatusOK, map[string]any{
		"items":    enriched,
		"has_more": resp.HasMore,
	})
}

// @Summary      Общий счётчик непрочитанных сообщений (бейдж в навигации)
// @Tags         Chat
// @Security     BearerAuth
// @Produce      json
// @Success      200  {object}  APIResponse{data=object{count=int64}}
// @Failure      401  {object}  ErrorResponse
// @Router       /web/chat/unread-count [get]
// @Router       /mobile/chat/unread-count [get]
func (h *ChatHandler) GetUnreadCount(w http.ResponseWriter, r *http.Request) {
	token := tokenFromRequest(r)
	resp, err := h.chat.GetUnreadCount(r.Context(), token)
	if err != nil {
		writeChatGRPCError(w, err)
		return
	}
	writeSuccess(w, http.StatusOK, map[string]int64{"count": resp.Count})
}

// ─── Message endpoints ────────────────────────────────────────────────────────

// @Summary      История сообщений диалога
// @Description  Курсорная пагинация: использовать before ИЛИ after, не оба сразу. Сортировка sent_at DESC (новые первыми).
// @Tags         Chat
// @Security     BearerAuth
// @Produce      json
// @Param        id      path   string  true   "conversation_id"
// @Param        before  query  string  false  "cursor: загрузить сообщения старше этого ID (скролл вверх)"
// @Param        after   query  string  false  "cursor: загрузить сообщения новее этого ID (reconnect)"
// @Param        limit   query  int     false  "Количество (по умолчанию 50)"
// @Success      200  {object}  APIResponse{data=object{items=[]object,has_more=bool}}
// @Failure      401  {object}  ErrorResponse
// @Failure      403  {object}  ErrorResponse
// @Failure      404  {object}  ErrorResponse
// @Router       /web/chat/conversations/{id}/messages [get]
// @Router       /mobile/chat/conversations/{id}/messages [get]
func (h *ChatHandler) GetMessages(w http.ResponseWriter, r *http.Request) {
	token := tokenFromRequest(r)
	convID := r.PathValue("id")
	q := r.URL.Query()
	limit := parseIntQ(q.Get("limit"), 50)

	grpcReq := &pb.GetMessagesRequest{
		ConversationId: convID,
		Limit:          limit,
	}
	if before := q.Get("before"); before != "" {
		grpcReq.BeforeMessageId = &before
	}
	if after := q.Get("after"); after != "" {
		grpcReq.AfterMessageId = &after
	}

	resp, err := h.chat.GetMessages(r.Context(), token, grpcReq)
	if err != nil {
		writeChatGRPCError(w, err)
		return
	}

	items := make([]MessageResp, len(resp.Items))
	for i, m := range resp.Items {
		items[i] = protoMsgToResp(m)
	}
	writeSuccess(w, http.StatusOK, map[string]any{
		"items":    items,
		"has_more": resp.HasMore,
	})
}

// @Summary      Отправить сообщение
// @Tags         Chat
// @Security     BearerAuth
// @Accept       json
// @Produce      json
// @Param        id    path  string         true  "conversation_id"
// @Param        body  body  SendMessageReq true  "Текст сообщения"
// @Success      201  {object}  APIResponse{data=object}
// @Failure      400  {object}  ErrorResponse
// @Failure      401  {object}  ErrorResponse
// @Failure      403  {object}  ErrorResponse  "заблокирован или rate limit"
// @Failure      404  {object}  ErrorResponse
// @Failure      429  {object}  ErrorResponse  "rate limit: 30 сообщений в минуту"
// @Router       /web/chat/conversations/{id}/messages [post]
// @Router       /mobile/chat/conversations/{id}/messages [post]
func (h *ChatHandler) SendMessage(w http.ResponseWriter, r *http.Request) {
	token := tokenFromRequest(r)
	convID := r.PathValue("id")
	var req SendMessageReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	msg, err := h.chat.SendMessage(r.Context(), token, &pb.SendMessageRequest{
		ConversationId: convID,
		Content:        req.Content,
	})
	if err != nil {
		writeChatGRPCError(w, err)
		return
	}
	writeSuccess(w, http.StatusCreated, protoMsgToResp(msg))
}

// @Summary      Пометить сообщения прочитанными
// @Description  Помечает прочитанными все сообщения до last_message_id включительно. Возвращает обновлённый счётчик непрочитанных.
// @Tags         Chat
// @Security     BearerAuth
// @Accept       json
// @Produce      json
// @Param        id    path  string     true  "conversation_id"
// @Param        body  body  MarkReadReq true  "ID последнего прочитанного сообщения"
// @Success      200  {object}  APIResponse{data=object{new_unread_count=int64}}
// @Failure      400  {object}  ErrorResponse
// @Failure      401  {object}  ErrorResponse
// @Failure      403  {object}  ErrorResponse
// @Failure      404  {object}  ErrorResponse
// @Router       /web/chat/conversations/{id}/read [post]
// @Router       /mobile/chat/conversations/{id}/read [post]
func (h *ChatHandler) MarkRead(w http.ResponseWriter, r *http.Request) {
	token := tokenFromRequest(r)
	convID := r.PathValue("id")
	var req MarkReadReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	resp, err := h.chat.MarkRead(r.Context(), token, &pb.MarkReadRequest{
		ConversationId: convID,
		LastMessageId:  req.LastMessageID,
	})
	if err != nil {
		writeChatGRPCError(w, err)
		return
	}
	writeSuccess(w, http.StatusOK, map[string]int64{"new_unread_count": resp.NewUnreadCount})
}

// @Summary      Отозвать сообщение
// @Description  Soft-delete: только своё, только непрочитанное, в течение 5 минут после отправки. Оба участника получают обновление по WebSocket.
// @Tags         Chat
// @Security     BearerAuth
// @Param        id     path  string  true  "conversation_id"
// @Param        msgID  path  string  true  "message_id"
// @Success      204
// @Failure      401  {object}  ErrorResponse
// @Failure      403  {object}  ErrorResponse  "уже прочитано, истёк срок или чужое сообщение"
// @Failure      404  {object}  ErrorResponse
// @Router       /web/chat/conversations/{id}/messages/{msgID} [delete]
// @Router       /mobile/chat/conversations/{id}/messages/{msgID} [delete]
func (h *ChatHandler) DeleteMessage(w http.ResponseWriter, r *http.Request) {
	token := tokenFromRequest(r)
	if err := h.chat.DeleteMessage(r.Context(), token, &pb.DeleteMessageRequest{
		ConversationId: r.PathValue("id"),
		MessageId:      r.PathValue("msgID"),
	}); err != nil {
		writeChatGRPCError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// @Summary      Редактировать сообщение
// @Description  Только своё сообщение, в течение 5 минут после отправки (независимо от статуса прочтения). Оба участника получают обновление по WebSocket.
// @Tags         Chat
// @Security     BearerAuth
// @Accept       json
// @Produce      json
// @Param        id     path  string         true  "conversation_id"
// @Param        msgID  path  string         true  "message_id"
// @Param        body   body  EditMessageReq true  "Новый текст сообщения"
// @Success      200  {object}  APIResponse{data=object}
// @Failure      400  {object}  ErrorResponse
// @Failure      401  {object}  ErrorResponse
// @Failure      403  {object}  ErrorResponse  "истёк срок или чужое сообщение"
// @Failure      404  {object}  ErrorResponse
// @Router       /web/chat/conversations/{id}/messages/{msgID} [patch]
// @Router       /mobile/chat/conversations/{id}/messages/{msgID} [patch]
func (h *ChatHandler) EditMessage(w http.ResponseWriter, r *http.Request) {
	token := tokenFromRequest(r)
	var req EditMessageReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	msg, err := h.chat.EditMessage(r.Context(), token, &pb.EditMessageRequest{
		ConversationId: r.PathValue("id"),
		MessageId:      r.PathValue("msgID"),
		Content:        req.Content,
	})
	if err != nil {
		writeChatGRPCError(w, err)
		return
	}
	writeSuccess(w, http.StatusOK, protoMsgToResp(msg))
}

// ─── Block / Mute endpoints ───────────────────────────────────────────────────

// @Summary      Заблокировать пользователя в чате
// @Description  Заблокированный пользователь не сможет отправить сообщение. Влияет только на чат.
// @Tags         Chat
// @Security     BearerAuth
// @Param        userID  path  string  true  "ID пользователя для блокировки"
// @Success      204
// @Failure      401  {object}  ErrorResponse
// @Failure      400  {object}  ErrorResponse
// @Router       /web/chat/users/{userID}/block [post]
// @Router       /mobile/chat/users/{userID}/block [post]
func (h *ChatHandler) BlockUser(w http.ResponseWriter, r *http.Request) {
	token := tokenFromRequest(r)
	if err := h.chat.BlockUser(r.Context(), token, &pb.BlockUserRequest{
		UserId: r.PathValue("userID"),
	}); err != nil {
		writeChatGRPCError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// @Summary      Разблокировать пользователя в чате
// @Tags         Chat
// @Security     BearerAuth
// @Param        userID  path  string  true  "ID пользователя для разблокировки"
// @Success      204
// @Failure      401  {object}  ErrorResponse
// @Failure      400  {object}  ErrorResponse
// @Router       /web/chat/users/{userID}/block [delete]
// @Router       /mobile/chat/users/{userID}/block [delete]
func (h *ChatHandler) UnblockUser(w http.ResponseWriter, r *http.Request) {
	token := tokenFromRequest(r)
	if err := h.chat.UnblockUser(r.Context(), token, &pb.UnblockUserRequest{
		UserId: r.PathValue("userID"),
	}); err != nil {
		writeChatGRPCError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// @Summary      Список заблокированных пользователей
// @Tags         Chat
// @Security     BearerAuth
// @Produce      json
// @Success      200  {object}  APIResponse{data=object{user_ids=[]string}}
// @Failure      401  {object}  ErrorResponse
// @Router       /web/chat/users/blocked [get]
// @Router       /mobile/chat/users/blocked [get]
func (h *ChatHandler) GetBlockedUsers(w http.ResponseWriter, r *http.Request) {
	token := tokenFromRequest(r)
	resp, err := h.chat.GetBlockedUsers(r.Context(), token)
	if err != nil {
		writeChatGRPCError(w, err)
		return
	}
	writeSuccess(w, http.StatusOK, map[string][]string{"user_ids": resp.UserIds})
}

// @Summary      Замьютить диалог
// @Description  Подавляет push/email-уведомления для этого диалога. Сообщения по-прежнему доставляются.
// @Tags         Chat
// @Security     BearerAuth
// @Param        id  path  string  true  "conversation_id"
// @Success      204
// @Failure      401  {object}  ErrorResponse
// @Failure      403  {object}  ErrorResponse
// @Failure      404  {object}  ErrorResponse
// @Router       /web/chat/conversations/{id}/mute [post]
// @Router       /mobile/chat/conversations/{id}/mute [post]
func (h *ChatHandler) MuteConversation(w http.ResponseWriter, r *http.Request) {
	token := tokenFromRequest(r)
	if err := h.chat.MuteConversation(r.Context(), token, &pb.MuteConversationRequest{
		ConversationId: r.PathValue("id"),
	}); err != nil {
		writeChatGRPCError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// @Summary      Снять мьют с диалога
// @Tags         Chat
// @Security     BearerAuth
// @Param        id  path  string  true  "conversation_id"
// @Success      204
// @Failure      401  {object}  ErrorResponse
// @Failure      403  {object}  ErrorResponse
// @Failure      404  {object}  ErrorResponse
// @Router       /web/chat/conversations/{id}/mute [delete]
// @Router       /mobile/chat/conversations/{id}/mute [delete]
func (h *ChatHandler) UnmuteConversation(w http.ResponseWriter, r *http.Request) {
	token := tokenFromRequest(r)
	if err := h.chat.UnmuteConversation(r.Context(), token, &pb.UnmuteConversationRequest{
		ConversationId: r.PathValue("id"),
	}); err != nil {
		writeChatGRPCError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ─── WebSocket endpoint ───────────────────────────────────────────────────────

// @Summary      WebSocket: real-time поток сообщений диалога
// @Description  Обновляет HTTP-соединение до WebSocket. Клиент отправляет JSON-сообщения, сервер присылает MessageEvent.\n\nКлиент → сервер: {"type":"message","content":"..."} или {"type":"typing"}\n\nСервер → клиент: MessageEvent JSON с полем kind: KIND_MESSAGE | KIND_SYSTEM | KIND_TYPING.\n\nПри переподключении — сначала вызвать GET /messages?after=<last_id> для догона пропущенных сообщений.
// @Tags         Chat
// @Security     BearerAuth
// @Param        id  path  string  true  "conversation_id"
// @Success      101  "Switching Protocols"
// @Failure      401  {object}  ErrorResponse
// @Failure      403  {object}  ErrorResponse
// @Failure      404  {object}  ErrorResponse
// @Router       /web/chat/conversations/{id}/ws [get]
// @Router       /mobile/chat/conversations/{id}/ws [get]
// StreamWS обновляет HTTP до WebSocket и проксирует события ↔ gRPC stream.
//
// WS протокол клиент→сервер:
//
//	{"type":"message","content":"..."}
//	{"type":"typing"}
//
// WS протокол сервер→клиент: MessageEvent JSON (поле kind: KIND_MESSAGE|KIND_SYSTEM|KIND_TYPING).
func (h *ChatHandler) StreamWS(w http.ResponseWriter, r *http.Request) {
	token := tokenFromRequest(r)
	convID := r.PathValue("id")

	wsConn, err := wsUpgrader.Upgrade(w, r, nil)
	if err != nil {
		h.log.Warn("ws upgrade failed", "error", err)
		return
	}
	defer wsConn.Close()

	wsConn.SetReadDeadline(time.Now().Add(wsPongWait))
	wsConn.SetPongHandler(func(string) error {
		wsConn.SetReadDeadline(time.Now().Add(wsPongWait))
		return nil
	})

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	stream, err := h.chat.StreamMessages(ctx, token, &pb.StreamMessagesRequest{
		ConversationId: convID,
	})
	if err != nil {
		h.log.Warn("StreamMessages open failed", "error", err)
		return
	}

	// Ping goroutine
	go func() {
		ticker := time.NewTicker(wsPingInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				if err := wsConn.WriteMessage(websocket.PingMessage, nil); err != nil {
					cancel()
					return
				}
			case <-ctx.Done():
				return
			}
		}
	}()

	// gRPC stream → WS goroutine
	go func() {
		for {
			event, err := stream.Recv()
			if err != nil {
				cancel()
				return
			}
			if err := wsConn.WriteJSON(protoEventToResp(event)); err != nil {
				cancel()
				return
			}
		}
	}()

	// WS → gRPC (main loop)
	for {
		var msg wsClientMsg
		if err := wsConn.ReadJSON(&msg); err != nil {
			return
		}
		switch msg.Type {
		case "message":
			if _, err := h.chat.SendMessage(ctx, token, &pb.SendMessageRequest{
				ConversationId: convID,
				Content:        msg.Content,
			}); err != nil {
				h.log.Warn("ws SendMessage failed", "error", err)
			}
		case "typing":
			_ = h.chat.NotifyTyping(ctx, token, &pb.NotifyTypingRequest{
				ConversationId: convID,
			})
		}
	}
}

// ─── Error helper ─────────────────────────────────────────────────────────────

func writeChatGRPCError(w http.ResponseWriter, err error) {
	st, ok := status.FromError(err)
	if !ok {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	switch st.Code() {
	case codes.NotFound:
		writeError(w, http.StatusNotFound, st.Message())
	case codes.InvalidArgument:
		writeError(w, http.StatusBadRequest, st.Message())
	case codes.PermissionDenied:
		writeError(w, http.StatusForbidden, st.Message())
	case codes.Unauthenticated:
		writeError(w, http.StatusUnauthorized, st.Message())
	case codes.ResourceExhausted:
		writeError(w, http.StatusTooManyRequests, st.Message())
	default:
		writeError(w, http.StatusInternalServerError, st.Message())
	}
}
