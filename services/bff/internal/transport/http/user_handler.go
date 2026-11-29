package http

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	rentpb "github.com/GrabIt-org/grabit-backend/gen/rent"
	pb "github.com/GrabIt-org/grabit-backend/gen/user"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// ─── Interfaces ───────────────────────────────────────────────────────────────

// UserServiceClient — интерфейс для вызова User Service из BFF.
type UserServiceClient interface {
	CompleteProfile(ctx context.Context, accessToken string, req *pb.CompleteProfileRequest) (*pb.UserResponse, error)
	UpdateProfile(ctx context.Context, accessToken string, req *pb.UpdateProfileRequest) (*pb.UserResponse, error)
	UpdateLanguage(ctx context.Context, accessToken, language string) (*pb.UserResponse, error)
	GetMe(ctx context.Context, accessToken string) (*pb.UserResponse, error)
	UploadAvatar(ctx context.Context, accessToken string, data []byte) (string, error)
	RemoveAvatar(ctx context.Context, accessToken string) error
	DeleteUser(ctx context.Context, accessToken string) error
	GetUserProfile(ctx context.Context, username string) (*pb.PublicUserResponse, error)
	GetUserProfileByID(ctx context.Context, userID string) (*pb.PublicUserResponse, error)
	CheckUsername(ctx context.Context, username string) (bool, error)
}

// ListingsCounter — минимальный интерфейс для получения счётчика объявлений из Rent Service.
type ListingsCounter interface {
	SearchListings(ctx context.Context, req *rentpb.SearchListingsRequest) (*rentpb.SearchListingsResponse, error)
}

// SSOLogout — подмножество SSOService, нужное UserHandler для удаления сессии при DeleteUser.
type SSOLogout interface {
	Logout(ctx context.Context, sessionID, clientType string) error
}

// ─── Request DTOs ─────────────────────────────────────────────────────────────

// CompleteProfileReq — тело запроса для завершения профиля.
type CompleteProfileReq struct {
	Username  string  `json:"username"  example:"alex_92"`
	FirstName string  `json:"first_name" example:"Александр"`
	LastName  string  `json:"last_name"  example:"Беляев"`
	BirthDate string  `json:"birth_date" example:"1992-06-15"` // YYYY-MM-DD
	Gender    *string `json:"gender"           example:"male"` // male | female | other
	Phone     *string `json:"phone"            example:"+79161234567"`
}

// UpdateLanguageReq — тело запроса для смены языка интерфейса.
type UpdateLanguageReq struct {
	Language string `json:"language" example:"en"` // "en" | "ru"
}

// UpdateProfileReq — тело запроса для обновления профиля (все поля необязательные).
type UpdateProfileReq struct {
	FirstName *string `json:"first_name"           example:"Александр"`
	LastName  *string `json:"last_name"            example:"Беляев"`
	Gender    *string `json:"gender"               example:"male"`       // male | female | other
	BirthDate *string `json:"birth_date"           example:"1992-06-15"` // YYYY-MM-DD
	Phone     *string `json:"phone"                example:"+79161234567"`
}

// ─── Response DTOs ────────────────────────────────────────────────────────────

// APIResponse — конверт успешного ответа.
type APIResponse struct {
	OK   bool `json:"ok"   example:"true"`
	Data any  `json:"data,omitempty"`
}

// ErrorResponse — конверт ошибочного ответа.
type ErrorResponse struct {
	OK    bool   `json:"ok"    example:"false"`
	Error string `json:"error" example:"error message"`
}

// OKResponse — ответ без данных (удаление, logout, и т.п.).
type OKResponse struct {
	OK bool `json:"ok" example:"true"`
}

// UserProfileResp — полный профиль пользователя (только для владельца).
type UserProfileResp struct {
	ID                    string  `json:"id"                     example:"550e8400-e29b-41d4-a716-446655440000"`
	Email                 string  `json:"email"                  example:"user@example.com"`
	Username              string  `json:"username"               example:"alex_92"`
	FirstName             string  `json:"first_name"             example:"Александр"`
	LastName              string  `json:"last_name"              example:"Беляев"`
	Gender                *string `json:"gender"                 example:"male"`
	BirthDate             *string `json:"birth_date"             example:"1992-06-15"`
	Phone                 *string `json:"phone"                  example:"+79161234567"`
	Language              string  `json:"language"               example:"ru"`
	AvatarURL             *string `json:"avatar_url"             example:"https://minio.example.com/avatars/abc.jpg"`
	ProfileComplete       bool    `json:"profile_complete"                  example:"false"`
	IsPremium             bool    `json:"is_premium"                        example:"false"`
	SubscriptionTier      string  `json:"subscription_tier"                 example:"free"`
	SubscriptionExpiresAt *string `json:"subscription_expires_at"           example:"2026-07-08T12:00:00Z"`
	ActiveListingsCount   int32   `json:"active_listings_count"             example:"3"`
	AvgRatingAsOwner      float64 `json:"avg_rating_as_owner"               example:"4.8"`
	ReviewCountAsOwner    int32   `json:"review_count_as_owner"             example:"12"`
	AvgRatingAsRenter     float64 `json:"avg_rating_as_renter"              example:"4.9"`
	ReviewCountAsRenter   int32   `json:"review_count_as_renter"            example:"5"`
	CreatedAt             string  `json:"created_at"                        example:"2024-01-15T10:30:00Z"`
}

// PublicUserProfileResp — публичный профиль (виден всем без авторизации).
type PublicUserProfileResp struct {
	ID                  string  `json:"id"                     example:"550e8400-e29b-41d4-a716-446655440000"`
	Username            string  `json:"username"               example:"alex_92"`
	FirstName           string  `json:"first_name"             example:"Александр"`
	LastName            string  `json:"last_name"              example:"Беляев"`
	AvatarURL           *string `json:"avatar_url"             example:"https://minio.example.com/avatars/abc.jpg"`
	IsPremium           bool    `json:"is_premium"             example:"false"`
	ActiveListingsCount int32   `json:"active_listings_count"  example:"3"`
	AvgRatingAsOwner    float64 `json:"avg_rating_as_owner"    example:"4.8"`
	ReviewCountAsOwner  int32   `json:"review_count_as_owner"  example:"12"`
	AvgRatingAsRenter   float64 `json:"avg_rating_as_renter"   example:"4.9"`
	ReviewCountAsRenter int32   `json:"review_count_as_renter" example:"5"`
	CreatedAt           string  `json:"created_at"             example:"2024-01-15T10:30:00Z"`
}

// AvatarResp — ответ на загрузку аватара.
type AvatarResp struct {
	AvatarURL string `json:"avatar_url" example:"https://minio.example.com/avatars/abc.jpg"`
}

// UsernameCheckResp — ответ на проверку доступности username.
type UsernameCheckResp struct {
	Available bool `json:"available" example:"true"`
}

// ─── Handler ──────────────────────────────────────────────────────────────────

type UserHandler struct {
	log     *slog.Logger
	userSvc UserServiceClient
	ssoSvc  SSOLogout
	rent    ListingsCounter
}

func NewUserHandler(log *slog.Logger, userSvc UserServiceClient, ssoSvc SSOLogout, rent ListingsCounter) *UserHandler {
	return &UserHandler{log: log, userSvc: userSvc, ssoSvc: ssoSvc, rent: rent}
}

func (h *UserHandler) accessToken(r *http.Request) string {
	return strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
}

// CompleteProfile godoc
// @Summary      Завершение профиля
// @Description  Заполняет обязательные поля при первом входе (profile_complete = false). Username уникален и не меняется после.
// @Tags         Users
// @Security     BearerAuth
// @Accept       json
// @Produce      json
// @Param        body  body      CompleteProfileReq  true  "Данные профиля"
// @Success      200   {object}  APIResponse{data=UserProfileResp}
// @Failure      400   {object}  ErrorResponse  "Невалидные данные"
// @Failure      401   {object}  ErrorResponse  "Не авторизован"
// @Failure      409   {object}  ErrorResponse  "Username уже занят"
// @Router       /web/users/me/profile/complete [post]
// @Router       /mobile/users/me/profile/complete [post]
func (h *UserHandler) CompleteProfile(w http.ResponseWriter, r *http.Request) {
	log := h.log.With("request_id", RequestIDFromContext(r.Context()))

	var body CompleteProfileReq
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	req := &pb.CompleteProfileRequest{
		Username:  body.Username,
		FirstName: body.FirstName,
		LastName:  body.LastName,
		BirthDate: body.BirthDate,
		Gender:    body.Gender,
		Phone:     body.Phone,
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	resp, err := h.userSvc.CompleteProfile(ctx, h.accessToken(r), req)
	if err != nil {
		log.Error("CompleteProfile failed", "error", err)
		writeGRPCError(w, err)
		return
	}

	writeSuccess(w, http.StatusOK, toUserProfileResp(resp))
}

// UpdateProfile godoc
// @Summary      Обновление профиля
// @Description  Обновляет изменяемые поля профиля. Username и email менять нельзя. Передавай только те поля, которые хочешь изменить.
// @Tags         Users
// @Security     BearerAuth
// @Accept       json
// @Produce      json
// @Param        body  body      UpdateProfileReq  true  "Изменяемые поля"
// @Success      200   {object}  APIResponse{data=UserProfileResp}
// @Failure      400   {object}  ErrorResponse
// @Failure      401   {object}  ErrorResponse
// @Router       /web/users/me/profile [put]
// @Router       /mobile/users/me/profile [put]
func (h *UserHandler) UpdateProfile(w http.ResponseWriter, r *http.Request) {
	log := h.log.With("request_id", RequestIDFromContext(r.Context()))

	var body UpdateProfileReq
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	req := &pb.UpdateProfileRequest{
		FirstName: body.FirstName,
		LastName:  body.LastName,
		Gender:    body.Gender,
		BirthDate: body.BirthDate,
		Phone:     body.Phone,
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	resp, err := h.userSvc.UpdateProfile(ctx, h.accessToken(r), req)
	if err != nil {
		log.Error("UpdateProfile failed", "error", err)
		writeGRPCError(w, err)
		return
	}

	writeSuccess(w, http.StatusOK, toUserProfileResp(resp))
}

// GetMe godoc
// @Summary      Свой профиль
// @Description  Возвращает полный профиль авторизованного пользователя включая email, телефон и оба рейтинга.
// @Tags         Users
// @Security     BearerAuth
// @Produce      json
// @Success      200  {object}  APIResponse{data=UserProfileResp}
// @Failure      401  {object}  ErrorResponse
// @Router       /web/users/me [get]
// @Router       /mobile/users/me [get]
func (h *UserHandler) GetMe(w http.ResponseWriter, r *http.Request) {
	log := h.log.With("request_id", RequestIDFromContext(r.Context()))

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	resp, err := h.userSvc.GetMe(ctx, h.accessToken(r))
	if err != nil {
		log.Error("GetMe failed", "error", err)
		writeGRPCError(w, err)
		return
	}

	count := h.fetchListingsCount(ctx, resp.Id)
	result := toUserProfileResp(resp)
	result.ActiveListingsCount = count
	writeSuccess(w, http.StatusOK, result)
}

// DeleteUser godoc
// @Summary      Удалить аккаунт
// @Description  Мягкое удаление (soft delete). Сессия немедленно отзывается.
// @Tags         Users
// @Security     BearerAuth
// @Produce      json
// @Success      200  {object}  OKResponse
// @Failure      401  {object}  ErrorResponse
// @Router       /web/users/me [delete]
// @Router       /mobile/users/me [delete]
func (h *UserHandler) DeleteUser(w http.ResponseWriter, r *http.Request) {
	log := h.log.With("request_id", RequestIDFromContext(r.Context()))
	clientType := detectClientFromPath(r.URL.Path)

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	if err := h.userSvc.DeleteUser(ctx, h.accessToken(r)); err != nil {
		log.Error("DeleteUser failed", "error", err)
		writeGRPCError(w, err)
		return
	}

	// session_id берём из контекста: middleware кладёт его туда до того,
	// как перезаписывает Authorization хедер access token-ом Keycloak.
	if sessionID, ok := r.Context().Value(sessionIDKey).(string); ok && sessionID != "" {
		if err := h.ssoSvc.Logout(ctx, sessionID, clientType); err != nil {
			log.Warn("failed to revoke session after delete", "error", err)
		}
	}

	if clientType == "web" {
		http.SetCookie(w, &http.Cookie{
			Name:     "session_id",
			Value:    "",
			Path:     "/",
			HttpOnly: true,
			Secure:   true,
			SameSite: http.SameSiteStrictMode,
			MaxAge:   -1,
		})
	}

	writeSuccess(w, http.StatusOK, nil)
}

// UploadAvatar godoc
// @Summary      Загрузить аватар
// @Description  Принимает изображение (image/jpeg, image/png, image/webp), максимум 4 МБ. Старый аватар заменяется.
// @Tags         Users
// @Security     BearerAuth
// @Accept       multipart/form-data
// @Produce      json
// @Param        avatar  formData  file  true  "Файл изображения"
// @Success      200  {object}  APIResponse{data=AvatarResp}
// @Failure      400  {object}  ErrorResponse  "Файл отсутствует или слишком большой"
// @Failure      401  {object}  ErrorResponse
// @Router       /web/users/me/avatar [post]
// @Router       /mobile/users/me/avatar [post]
func (h *UserHandler) UploadAvatar(w http.ResponseWriter, r *http.Request) {
	log := h.log.With("request_id", RequestIDFromContext(r.Context()))

	const maxSize = 20 << 20 // 4 MB
	r.Body = http.MaxBytesReader(w, r.Body, maxSize)
	if err := r.ParseMultipartForm(maxSize); err != nil {
		writeError(w, http.StatusBadRequest, "file too large or bad multipart (max 4MB)")
		return
	}

	file, _, err := r.FormFile("avatar")
	if err != nil {
		writeError(w, http.StatusBadRequest, "avatar field required")
		return
	}
	defer file.Close()

	data, err := io.ReadAll(file)
	if err != nil {
		log.Error("failed to read avatar file", "error", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	avatarURL, err := h.userSvc.UploadAvatar(ctx, h.accessToken(r), data)
	if err != nil {
		log.Error("UploadAvatar failed", "error", err)
		writeGRPCError(w, err)
		return
	}

	writeSuccess(w, http.StatusOK, AvatarResp{AvatarURL: avatarURL})
}

// RemoveAvatar godoc
// @Summary      Удалить аватар
// @Description  Сбрасывает аватар к дефолтному.
// @Tags         Users
// @Security     BearerAuth
// @Produce      json
// @Success      200  {object}  OKResponse
// @Failure      401  {object}  ErrorResponse
// @Router       /web/users/me/avatar [delete]
// @Router       /mobile/users/me/avatar [delete]
func (h *UserHandler) RemoveAvatar(w http.ResponseWriter, r *http.Request) {
	log := h.log.With("request_id", RequestIDFromContext(r.Context()))

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	if err := h.userSvc.RemoveAvatar(ctx, h.accessToken(r)); err != nil {
		log.Error("RemoveAvatar failed", "error", err)
		writeGRPCError(w, err)
		return
	}

	writeSuccess(w, http.StatusOK, nil)
}

// GetUserProfile godoc
// @Summary      Публичный профиль по username
// @Description  Возвращает публичный профиль пользователя по username. Авторизация не требуется.
// @Tags         Users
// @Produce      json
// @Param        username  path  string  true  "Username пользователя"  example("alex_92")
// @Success      200  {object}  APIResponse{data=PublicUserProfileResp}
// @Failure      404  {object}  ErrorResponse  "Пользователь не найден"
// @Router       /web/users/{username} [get]
// @Router       /mobile/users/{username} [get]
func (h *UserHandler) GetUserProfile(w http.ResponseWriter, r *http.Request) {
	log := h.log.With("request_id", RequestIDFromContext(r.Context()))
	username := r.PathValue("username")

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	resp, err := h.userSvc.GetUserProfile(ctx, username)
	if err != nil {
		log.Error("GetUserProfile failed", "error", err, "username", username)
		writeGRPCError(w, err)
		return
	}

	count := h.fetchListingsCount(ctx, resp.Id)
	result := toPublicUserProfileResp(resp)
	result.ActiveListingsCount = count
	writeSuccess(w, http.StatusOK, result)
}

// GetUserProfileByID godoc
// @Summary      Публичный профиль по ID
// @Description  Возвращает публичный профиль пользователя по внутреннему ID. Авторизация не требуется.
// @Tags         Users
// @Produce      json
// @Param        id  path  string  true  "Внутренний ID пользователя (UUID)"  example("550e8400-e29b-41d4-a716-446655440000")
// @Success      200  {object}  APIResponse{data=PublicUserProfileResp}
// @Failure      400  {object}  ErrorResponse  "Невалидный UUID"
// @Failure      404  {object}  ErrorResponse  "Пользователь не найден"
// @Router       /web/users/id/{id} [get]
// @Router       /mobile/users/id/{id} [get]
func (h *UserHandler) GetUserProfileByID(w http.ResponseWriter, r *http.Request) {
	log := h.log.With("request_id", RequestIDFromContext(r.Context()))
	id := r.PathValue("id")

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	resp, err := h.userSvc.GetUserProfileByID(ctx, id)
	if err != nil {
		log.Error("GetUserProfileByID failed", "error", err, "id", id)
		writeGRPCError(w, err)
		return
	}

	count := h.fetchListingsCount(ctx, resp.Id)
	result := toPublicUserProfileResp(resp)
	result.ActiveListingsCount = count
	writeSuccess(w, http.StatusOK, result)
}

// CheckUsername godoc
// @Summary      Проверить username
// @Description  Проверяет, свободен ли username. Авторизация не требуется.
// @Tags         Users
// @Produce      json
// @Param        q  query  string  true  "Username для проверки"  example("alex_92")
// @Success      200  {object}  APIResponse{data=UsernameCheckResp}
// @Failure      400  {object}  ErrorResponse  "Параметр q обязателен"
// @Router       /web/users/username-check [get]
// @Router       /mobile/users/username-check [get]
func (h *UserHandler) CheckUsername(w http.ResponseWriter, r *http.Request) {
	log := h.log.With("request_id", RequestIDFromContext(r.Context()))
	username := r.URL.Query().Get("q")
	if username == "" {
		writeError(w, http.StatusBadRequest, "query parameter 'q' is required")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	available, err := h.userSvc.CheckUsername(ctx, username)
	if err != nil {
		log.Error("CheckUsername failed", "error", err)
		writeGRPCError(w, err)
		return
	}

	writeSuccess(w, http.StatusOK, UsernameCheckResp{Available: available})
}

// UpdateLanguage godoc
// @Summary      Сменить язык интерфейса
// @Description  Обновляет язык пользователя ("en" или "ru"). Значение не перезаписывается при повторном входе.
// @Tags         Users
// @Security     BearerAuth
// @Accept       json
// @Produce      json
// @Param        body  body  UpdateLanguageReq  true  "Язык интерфейса"
// @Success      200   {object}  APIResponse{data=UserProfileResp}
// @Failure      400   {object}  ErrorResponse
// @Failure      401   {object}  ErrorResponse
// @Router       /web/users/me/language [put]
// @Router       /mobile/users/me/language [put]
func (h *UserHandler) UpdateLanguage(w http.ResponseWriter, r *http.Request) {
	log := h.log.With("request_id", RequestIDFromContext(r.Context()))

	var body struct {
		Language string `json:"language"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	resp, err := h.userSvc.UpdateLanguage(ctx, h.accessToken(r), body.Language)
	if err != nil {
		log.Error("UpdateLanguage failed", "error", err)
		writeGRPCError(w, err)
		return
	}

	count := h.fetchListingsCount(ctx, resp.Id)
	result := toUserProfileResp(resp)
	result.ActiveListingsCount = count
	writeSuccess(w, http.StatusOK, result)
}

// fetchListingsCount возвращает количество активных объявлений пользователя.
// При ошибке или отсутствии Rent клиента возвращает 0.
func (h *UserHandler) fetchListingsCount(ctx context.Context, ownerID string) int32 {
	if h.rent == nil || ownerID == "" {
		return 0
	}
	resp, err := h.rent.SearchListings(ctx, &rentpb.SearchListingsRequest{
		OwnerId:  &ownerID,
		Page:     1,
		PageSize: 1,
	})
	if err != nil {
		return 0
	}
	return int32(resp.Total)
}

// ─── Response helpers ─────────────────────────────────────────────────────────

func writeSuccess(w http.ResponseWriter, httpStatus int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(httpStatus)
	_ = json.NewEncoder(w).Encode(APIResponse{OK: true, Data: data})
}

func writeError(w http.ResponseWriter, httpStatus int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(httpStatus)
	_ = json.NewEncoder(w).Encode(ErrorResponse{OK: false, Error: msg})
}

// writeGRPCError преобразует gRPC-ошибку в HTTP-ответ.
// Внутренние детали gRPC не проникают в тело ответа — только для InvalidArgument
// используется message (это валидационное сообщение, безопасное для клиента).
func writeGRPCError(w http.ResponseWriter, err error) {
	st, ok := status.FromError(err)
	if !ok {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	switch st.Code() {
	case codes.NotFound:
		writeError(w, http.StatusNotFound, "not found")
	case codes.AlreadyExists:
		writeError(w, http.StatusConflict, "already exists")
	case codes.InvalidArgument:
		writeError(w, http.StatusBadRequest, st.Message())
	case codes.Unauthenticated:
		writeError(w, http.StatusUnauthorized, "unauthorized")
	case codes.PermissionDenied:
		writeError(w, http.StatusForbidden, "forbidden")
	default:
		writeError(w, http.StatusInternalServerError, "internal error")
	}
}

// ─── Proto → DTO mappers ──────────────────────────────────────────────────────

func toUserProfileResp(u *pb.UserResponse) UserProfileResp {
	r := UserProfileResp{
		ID:                  u.Id,
		Email:               u.Email,
		Username:            u.Username,
		FirstName:           u.FirstName,
		LastName:            u.LastName,
		Gender:              u.Gender,
		BirthDate:           u.BirthDate,
		Phone:               u.Phone,
		Language:            u.Language,
		AvatarURL:           u.AvatarUrl,
		ProfileComplete:     u.ProfileComplete,
		IsPremium:           u.IsPremium,
		SubscriptionTier:    u.SubscriptionTier,
		AvgRatingAsOwner:    u.AvgRatingAsOwner,
		ReviewCountAsOwner:  u.ReviewCountAsOwner,
		AvgRatingAsRenter:   u.AvgRatingAsRenter,
		ReviewCountAsRenter: u.ReviewCountAsRenter,
	}
	if u.CreatedAt != nil {
		r.CreatedAt = u.CreatedAt.AsTime().Format(time.RFC3339)
	}
	if u.SubscriptionExpiresAt != nil {
		s := u.SubscriptionExpiresAt.AsTime().Format(time.RFC3339)
		r.SubscriptionExpiresAt = &s
	}
	return r
}

func toPublicUserProfileResp(u *pb.PublicUserResponse) PublicUserProfileResp {
	r := PublicUserProfileResp{
		ID:                  u.Id,
		Username:            u.Username,
		FirstName:           u.FirstName,
		LastName:            u.LastName,
		AvatarURL:           u.AvatarUrl,
		IsPremium:           u.IsPremium,
		AvgRatingAsOwner:    u.AvgRatingAsOwner,
		ReviewCountAsOwner:  u.ReviewCountAsOwner,
		AvgRatingAsRenter:   u.AvgRatingAsRenter,
		ReviewCountAsRenter: u.ReviewCountAsRenter,
	}
	if u.CreatedAt != nil {
		r.CreatedAt = u.CreatedAt.AsTime().Format(time.RFC3339)
	}
	return r
}

// ─── Path/session helpers ─────────────────────────────────────────────────────

func detectClientFromPath(path string) string {
	if strings.Contains(path, "/mobile/") {
		return "mobile"
	}
	return "web"
}
