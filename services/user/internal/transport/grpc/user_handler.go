package grpc

import (
	"context"
	"errors"
	"log/slog"
	"time"

	pb "github.com/GrabIt-org/grabit-backend/gen/user"
	"github.com/GrabIt-org/grabit-backend/services/user/internal/repository/postgres"
	"github.com/GrabIt-org/grabit-backend/services/user/internal/service"
	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// UserServiceServer — интерфейс бизнес-логики, который реализует service.UserService.
type UserServiceServer interface {
	CreateUser(ctx context.Context, keycloakID uuid.UUID, email, language string) (userID string, profileComplete bool, err error)
	UpdateLanguage(ctx context.Context, keycloakID uuid.UUID, language string) (*postgres.User, error)
	CompleteProfile(ctx context.Context, keycloakID uuid.UUID, p postgres.CompleteProfileParams) (*postgres.User, error)
	UpdateProfile(ctx context.Context, keycloakID uuid.UUID, p postgres.UpdateProfileParams) (*postgres.User, error)
	GetMe(ctx context.Context, keycloakID uuid.UUID) (*postgres.User, error)
	GetUserProfile(ctx context.Context, username string) (*postgres.User, error)
	GetUserProfileByID(ctx context.Context, id uuid.UUID) (*postgres.User, error)
	UploadAvatar(ctx context.Context, keycloakID uuid.UUID, data []byte) (*postgres.User, error)
	RemoveAvatar(ctx context.Context, keycloakID uuid.UUID) error
	DeleteUser(ctx context.Context, keycloakID uuid.UUID) error
	CheckUsername(ctx context.Context, username string) (bool, error)
	ActivateSubscription(ctx context.Context, keycloakID uuid.UUID, plan string) error
	// Admin methods
	AdminGetUserRecord(ctx context.Context, id uuid.UUID) (*postgres.User, error)
	AdminListUsers(ctx context.Context, limit, offset int) ([]postgres.User, int64, error)
	AdminBlockUser(ctx context.Context, id uuid.UUID) error
	AdminUnblockUser(ctx context.Context, id uuid.UUID) error
	AdminGetUserStats(ctx context.Context) (totalUsers, newUsers7d, blockedUsers, deletedUsers int64, err error)
	AdminSetPremium(ctx context.Context, id uuid.UUID, plan string) error
	GetUserPhone(ctx context.Context, id uuid.UUID) (string, error)
}

type UserHandler struct {
	pb.UnimplementedUserServiceServer
	log *slog.Logger
	svc UserServiceServer
}

func NewUserHandler(log *slog.Logger, svc UserServiceServer) *UserHandler {
	return &UserHandler{log: log, svc: svc}
}

func (h *UserHandler) CreateUser(ctx context.Context, _ *emptypb.Empty) (*pb.CreateUserResponse, error) {
	keycloakID, email, err := h.authFromCtx(ctx)
	if err != nil {
		return nil, err
	}

	userID, profileComplete, err := h.svc.CreateUser(ctx, keycloakID, email, localeFromCtx(ctx))
	if err != nil {
		if errors.Is(err, postgres.ErrDeleted) {
			return nil, status.Error(codes.PermissionDenied, "account is deleted")
		}
		if errors.Is(err, postgres.ErrBlocked) {
			return nil, status.Error(codes.PermissionDenied, "account is blocked")
		}
		h.log.Error("CreateUser failed", "error", err)
		return nil, status.Error(codes.Internal, "internal error")
	}

	return &pb.CreateUserResponse{UserId: userID, ProfileComplete: profileComplete}, nil
}

func (h *UserHandler) CompleteProfile(ctx context.Context, req *pb.CompleteProfileRequest) (*pb.UserResponse, error) {
	keycloakID, _, err := h.authFromCtx(ctx)
	if err != nil {
		return nil, err
	}

	birthDate, err := time.Parse("2006-01-02", req.BirthDate)
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "invalid birth_date format, expected YYYY-MM-DD")
	}

	params := postgres.CompleteProfileParams{
		Username:  req.Username,
		FirstName: req.FirstName,
		LastName:  req.LastName,
		BirthDate: birthDate,
		Gender:    req.Gender,
		Phone:     req.Phone,
	}

	user, err := h.svc.CompleteProfile(ctx, keycloakID, params)
	if err != nil {
		if errors.Is(err, postgres.ErrUsernameTaken) {
			return nil, status.Error(codes.AlreadyExists, "username already taken")
		}
		if errors.Is(err, postgres.ErrNotFound) {
			return nil, status.Error(codes.NotFound, "user not found")
		}
		h.log.Error("CompleteProfile failed", "error", err)
		return nil, status.Error(codes.Internal, "internal error")
	}

	return toUserResponse(user), nil
}

func (h *UserHandler) UpdateProfile(ctx context.Context, req *pb.UpdateProfileRequest) (*pb.UserResponse, error) {
	keycloakID, _, err := h.authFromCtx(ctx)
	if err != nil {
		return nil, err
	}

	params := postgres.UpdateProfileParams{
		FirstName: req.FirstName,
		LastName:  req.LastName,
		Gender:    req.Gender,
		Phone:     req.Phone,
	}
	if req.BirthDate != nil {
		t, err := time.Parse("2006-01-02", *req.BirthDate)
		if err != nil {
			return nil, status.Error(codes.InvalidArgument, "invalid birth_date format, expected YYYY-MM-DD")
		}
		params.BirthDate = &t
	}

	user, err := h.svc.UpdateProfile(ctx, keycloakID, params)
	if err != nil {
		if errors.Is(err, postgres.ErrNotFound) {
			return nil, status.Error(codes.NotFound, "user not found")
		}
		h.log.Error("UpdateProfile failed", "error", err)
		return nil, status.Error(codes.Internal, "internal error")
	}

	return toUserResponse(user), nil
}

func (h *UserHandler) GetMe(ctx context.Context, _ *emptypb.Empty) (*pb.UserResponse, error) {
	keycloakID, _, err := h.authFromCtx(ctx)
	if err != nil {
		return nil, err
	}

	user, err := h.svc.GetMe(ctx, keycloakID)
	if err != nil {
		if errors.Is(err, postgres.ErrNotFound) {
			return nil, status.Error(codes.NotFound, "user not found")
		}
		h.log.Error("GetMe failed", "error", err)
		return nil, status.Error(codes.Internal, "internal error")
	}

	return toUserResponse(user), nil
}

func (h *UserHandler) GetUserProfile(ctx context.Context, req *pb.GetUserProfileRequest) (*pb.PublicUserResponse, error) {
	user, err := h.svc.GetUserProfile(ctx, req.Username)
	if err != nil {
		if errors.Is(err, postgres.ErrNotFound) {
			return nil, status.Error(codes.NotFound, "user not found")
		}
		h.log.Error("GetUserProfile failed", "error", err)
		return nil, status.Error(codes.Internal, "internal error")
	}

	return toPublicUserResponse(user), nil
}

func (h *UserHandler) GetUserProfileByID(ctx context.Context, req *pb.GetUserProfileByIDRequest) (*pb.PublicUserResponse, error) {
	id, err := uuid.Parse(req.UserId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid user_id")
	}

	user, err := h.svc.GetUserProfileByID(ctx, id)
	if err != nil {
		if errors.Is(err, postgres.ErrNotFound) {
			return nil, status.Error(codes.NotFound, "user not found")
		}
		h.log.Error("GetUserProfileByID failed", "error", err)
		return nil, status.Error(codes.Internal, "internal error")
	}

	return toPublicUserResponse(user), nil
}

func (h *UserHandler) GetContactByUserID(ctx context.Context, req *pb.GetContactByUserIDRequest) (*pb.ContactResponse, error) {
	id, err := uuid.Parse(req.UserId)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid user_id")
	}

	user, err := h.svc.GetUserProfileByID(ctx, id)
	if err != nil {
		if errors.Is(err, postgres.ErrNotFound) {
			return nil, status.Error(codes.NotFound, "user not found")
		}
		h.log.Error("GetContactByUserID failed", "error", err)
		return nil, status.Error(codes.Internal, "internal error")
	}

	return toContactResponse(user), nil
}

func (h *UserHandler) UploadAvatar(ctx context.Context, req *pb.UploadAvatarRequest) (*pb.UploadAvatarResponse, error) {
	keycloakID, _, err := h.authFromCtx(ctx)
	if err != nil {
		return nil, err
	}

	if len(req.Data) == 0 {
		return nil, status.Error(codes.InvalidArgument, "avatar data is empty")
	}
	if len(req.Data) > 4*1024*1024 {
		return nil, status.Error(codes.InvalidArgument, "avatar exceeds 4MB limit")
	}

	user, err := h.svc.UploadAvatar(ctx, keycloakID, req.Data)
	if err != nil {
		h.log.Error("UploadAvatar failed", "error", err)
		return nil, status.Error(codes.Internal, "internal error")
	}

	return &pb.UploadAvatarResponse{AvatarUrl: *user.AvatarKey}, nil
}

func (h *UserHandler) RemoveAvatar(ctx context.Context, _ *emptypb.Empty) (*emptypb.Empty, error) {
	keycloakID, _, err := h.authFromCtx(ctx)
	if err != nil {
		return nil, err
	}

	if err = h.svc.RemoveAvatar(ctx, keycloakID); err != nil {
		h.log.Error("RemoveAvatar failed", "error", err)
		return nil, status.Error(codes.Internal, "internal error")
	}

	return &emptypb.Empty{}, nil
}

func (h *UserHandler) DeleteUser(ctx context.Context, _ *emptypb.Empty) (*emptypb.Empty, error) {
	keycloakID, _, err := h.authFromCtx(ctx)
	if err != nil {
		return nil, err
	}

	if err = h.svc.DeleteUser(ctx, keycloakID); err != nil {
		if errors.Is(err, postgres.ErrNotFound) {
			return nil, status.Error(codes.NotFound, "user not found")
		}
		h.log.Error("DeleteUser failed", "error", err)
		return nil, status.Error(codes.Internal, "internal error")
	}

	return &emptypb.Empty{}, nil
}

func (h *UserHandler) UpdateLanguage(ctx context.Context, req *pb.UpdateLanguageRequest) (*pb.UserResponse, error) {
	keycloakID, _, err := h.authFromCtx(ctx)
	if err != nil {
		return nil, err
	}

	if req.Language != "en" && req.Language != "ru" {
		return nil, status.Errorf(codes.InvalidArgument, "language must be 'en' or 'ru'")
	}

	user, err := h.svc.UpdateLanguage(ctx, keycloakID, req.Language)
	if err != nil {
		if errors.Is(err, postgres.ErrNotFound) {
			return nil, status.Error(codes.NotFound, "user not found")
		}
		h.log.Error("UpdateLanguage failed", "error", err)
		return nil, status.Error(codes.Internal, "internal error")
	}

	return toUserResponse(user), nil
}

func (h *UserHandler) CheckUsername(ctx context.Context, req *pb.CheckUsernameRequest) (*pb.CheckUsernameResponse, error) {
	available, err := h.svc.CheckUsername(ctx, req.Username)
	if err != nil {
		h.log.Error("CheckUsername failed", "error", err)
		return nil, status.Error(codes.Internal, "internal error")
	}

	return &pb.CheckUsernameResponse{Available: available}, nil
}

func (h *UserHandler) ActivateSubscription(ctx context.Context, req *pb.ActivateSubscriptionRequest) (*pb.SubscriptionResponse, error) {
	keycloakID, _, err := h.authFromCtx(ctx)
	if err != nil {
		return nil, err
	}

	if err = h.svc.ActivateSubscription(ctx, keycloakID, req.Plan); err != nil {
		if errors.Is(err, postgres.ErrNotFound) {
			return nil, status.Error(codes.NotFound, "user not found")
		}
		if errors.Is(err, service.ErrInvalidPlan) {
			return nil, status.Errorf(codes.InvalidArgument, "invalid plan: %s", req.Plan)
		}
		h.log.Error("ActivateSubscription failed", "error", err)
		return nil, status.Error(codes.Internal, "internal error")
	}

	user, err := h.svc.GetMe(ctx, keycloakID)
	if err != nil {
		h.log.Error("ActivateSubscription: GetMe failed", "error", err)
		return nil, status.Error(codes.Internal, "internal error")
	}

	resp := &pb.SubscriptionResponse{SubscriptionTier: user.SubscriptionTier}
	if user.SubscriptionExpiresAt != nil {
		resp.SubscriptionExpiresAt = timestamppb.New(*user.SubscriptionExpiresAt)
	}
	return resp, nil
}

// ─── Admin handlers ───────────────────────────────────────────────────────────

func (h *UserHandler) AdminGetUserRecord(ctx context.Context, req *pb.AdminUserIDRequest) (*pb.AdminUserRecord, error) {
	id, err := uuid.Parse(req.Id)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid user id")
	}
	user, err := h.svc.AdminGetUserRecord(ctx, id)
	if err != nil {
		if errors.Is(err, postgres.ErrNotFound) {
			return nil, status.Error(codes.NotFound, "user not found")
		}
		h.log.Error("AdminGetUserRecord failed", "error", err)
		return nil, status.Error(codes.Internal, "internal error")
	}
	return toAdminUserRecord(user), nil
}

func (h *UserHandler) AdminListUsers(ctx context.Context, req *pb.AdminListUsersRequest) (*pb.AdminListUsersResponse, error) {
	users, total, err := h.svc.AdminListUsers(ctx, int(req.Limit), int(req.Offset))
	if err != nil {
		h.log.Error("AdminListUsers failed", "error", err)
		return nil, status.Error(codes.Internal, "internal error")
	}

	records := make([]*pb.AdminUserRecord, 0, len(users))
	for i := range users {
		records = append(records, toAdminUserRecord(&users[i]))
	}
	return &pb.AdminListUsersResponse{Users: records, Total: total}, nil
}

func (h *UserHandler) AdminBlockUser(ctx context.Context, req *pb.AdminUserIDRequest) (*emptypb.Empty, error) {
	id, err := uuid.Parse(req.Id)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid user id")
	}
	if err = h.svc.AdminBlockUser(ctx, id); err != nil {
		if errors.Is(err, postgres.ErrNotFound) {
			return nil, status.Error(codes.NotFound, "user not found")
		}
		h.log.Error("AdminBlockUser failed", "error", err)
		return nil, status.Error(codes.Internal, "internal error")
	}
	return &emptypb.Empty{}, nil
}

func (h *UserHandler) AdminUnblockUser(ctx context.Context, req *pb.AdminUserIDRequest) (*emptypb.Empty, error) {
	id, err := uuid.Parse(req.Id)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid user id")
	}
	if err = h.svc.AdminUnblockUser(ctx, id); err != nil {
		if errors.Is(err, postgres.ErrNotFound) {
			return nil, status.Error(codes.NotFound, "user not found")
		}
		h.log.Error("AdminUnblockUser failed", "error", err)
		return nil, status.Error(codes.Internal, "internal error")
	}
	return &emptypb.Empty{}, nil
}

func (h *UserHandler) AdminGetUserStats(ctx context.Context, _ *emptypb.Empty) (*pb.AdminUserStatsResponse, error) {
	total, new7d, blocked, deleted, err := h.svc.AdminGetUserStats(ctx)
	if err != nil {
		h.log.Error("AdminGetUserStats failed", "error", err)
		return nil, status.Error(codes.Internal, "internal error")
	}
	return &pb.AdminUserStatsResponse{
		TotalUsers:   total,
		NewUsers_7D:  new7d,
		BlockedUsers: blocked,
		DeletedUsers: deleted,
	}, nil
}

func (h *UserHandler) AdminSetPremium(ctx context.Context, req *pb.AdminSetPremiumRequest) (*pb.SubscriptionResponse, error) {
	id, err := uuid.Parse(req.Id)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid user id")
	}
	if err = h.svc.AdminSetPremium(ctx, id, req.Plan); err != nil {
		if errors.Is(err, postgres.ErrNotFound) {
			return nil, status.Error(codes.NotFound, "user not found")
		}
		if errors.Is(err, service.ErrInvalidPlan) {
			return nil, status.Errorf(codes.InvalidArgument, "invalid plan: %s", req.Plan)
		}
		h.log.Error("AdminSetPremium failed", "error", err)
		return nil, status.Error(codes.Internal, "internal error")
	}
	// Получаем актуальный статус подписки для ответа.
	user, err := h.svc.AdminGetUserRecord(ctx, id)
	if err != nil {
		h.log.Error("AdminSetPremium: AdminGetUserRecord failed", "error", err)
		return nil, status.Error(codes.Internal, "internal error")
	}
	resp := &pb.SubscriptionResponse{SubscriptionTier: user.SubscriptionTier}
	if user.SubscriptionExpiresAt != nil {
		resp.SubscriptionExpiresAt = timestamppb.New(*user.SubscriptionExpiresAt)
	}
	return resp, nil
}

func (h *UserHandler) GetUserPhone(ctx context.Context, req *pb.GetUserPhoneRequest) (*pb.GetUserPhoneResponse, error) {
	id, err := uuid.Parse(req.Id)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid user id")
	}
	phone, err := h.svc.GetUserPhone(ctx, id)
	if err != nil {
		if errors.Is(err, postgres.ErrNotFound) {
			return nil, status.Error(codes.NotFound, "user not found")
		}
		h.log.Error("GetUserPhone failed", "error", err)
		return nil, status.Error(codes.Internal, "internal error")
	}
	return &pb.GetUserPhoneResponse{Phone: phone}, nil
}

// ─── helpers ─────────────────────────────────────────────────────────────────

// authFromCtx извлекает keycloak_id и email из контекста (установлен интерцептором).
func (h *UserHandler) authFromCtx(ctx context.Context) (uuid.UUID, string, error) {
	rawID, ok := keycloakIDFromCtx(ctx)
	if !ok {
		return uuid.Nil, "", status.Error(codes.Unauthenticated, "missing keycloak_id in context")
	}
	keycloakID, err := uuid.Parse(rawID)
	if err != nil {
		return uuid.Nil, "", status.Errorf(codes.Unauthenticated, "invalid keycloak_id: %v", err)
	}
	return keycloakID, emailFromCtx(ctx), nil
}

func toUserResponse(u *postgres.User) *pb.UserResponse {
	resp := &pb.UserResponse{
		Id:                  u.ID.String(),
		Email:               u.Email,
		ProfileComplete:     u.IsProfileComplete(),
		AvgRatingAsOwner:    u.AvgRatingAsOwner,
		ReviewCountAsOwner:  u.ReviewCountAsOwner,
		AvgRatingAsRenter:   u.AvgRatingAsRenter,
		ReviewCountAsRenter: u.ReviewCountAsRenter,
		CreatedAt:           timestamppb.New(u.CreatedAt),
	}
	if u.Username != nil {
		resp.Username = *u.Username
	}
	if u.FirstName != nil {
		resp.FirstName = *u.FirstName
	}
	if u.LastName != nil {
		resp.LastName = *u.LastName
	}
	resp.Gender = u.Gender
	if u.BirthDate != nil {
		s := u.BirthDate.Format("2006-01-02")
		resp.BirthDate = &s
	}
	resp.Phone = u.Phone
	resp.AvatarUrl = u.AvatarKey
	resp.Language = u.Language
	resp.IsPremium = u.IsPremium()
	resp.SubscriptionTier = u.SubscriptionTier
	if u.SubscriptionExpiresAt != nil {
		resp.SubscriptionExpiresAt = timestamppb.New(*u.SubscriptionExpiresAt)
	}
	return resp
}

func toPublicUserResponse(u *postgres.User) *pb.PublicUserResponse {
	resp := &pb.PublicUserResponse{
		Id:                  u.ID.String(),
		AvgRatingAsOwner:    u.AvgRatingAsOwner,
		ReviewCountAsOwner:  u.ReviewCountAsOwner,
		AvgRatingAsRenter:   u.AvgRatingAsRenter,
		ReviewCountAsRenter: u.ReviewCountAsRenter,
		CreatedAt:           timestamppb.New(u.CreatedAt),
		AvatarUrl:           u.AvatarKey,
	}
	if u.Username != nil {
		resp.Username = *u.Username
	}
	if u.FirstName != nil {
		resp.FirstName = *u.FirstName
	}
	if u.LastName != nil {
		resp.LastName = *u.LastName
	}
	resp.IsPremium = u.IsPremium()
	return resp
}

func toContactResponse(u *postgres.User) *pb.ContactResponse {
	resp := &pb.ContactResponse{
		UserId: u.ID.String(),
		Email:  u.Email,
	}
	if u.FirstName != nil {
		resp.FirstName = *u.FirstName
	}
	if u.LastName != nil {
		resp.LastName = *u.LastName
	}
	return resp
}

func toAdminUserRecord(u *postgres.User) *pb.AdminUserRecord {
	rec := &pb.AdminUserRecord{
		Id:              u.ID.String(),
		KeycloakId:      u.KeycloakID.String(),
		Email:           u.Email,
		ProfileComplete: u.IsProfileComplete(),
		Blocked:         u.BlockedAt != nil,
		CreatedAt:       timestamppb.New(u.CreatedAt),
	}
	if u.Username != nil {
		rec.Username = *u.Username
	}
	if u.FirstName != nil {
		rec.FirstName = *u.FirstName
	}
	if u.LastName != nil {
		rec.LastName = *u.LastName
	}
	if u.DeletedAt != nil {
		rec.DeletedAt = timestamppb.New(*u.DeletedAt)
	}
	if u.BlockedAt != nil {
		rec.BlockedAt = timestamppb.New(*u.BlockedAt)
	}
	return rec
}

// Compile-time check: UserHandler реализует pb.UserServiceServer.
var _ pb.UserServiceServer = (*UserHandler)(nil)
