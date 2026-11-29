package rent

import (
	"context"
	"fmt"

	pb "github.com/GrabIt-org/grabit-backend/gen/rent"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/types/known/emptypb"
)

// Client — gRPC-клиент Rent Service для использования в BFF.
// При каждом защищённом вызове пробрасывает access_token в gRPC-метаданных.
type Client struct {
	conn   *grpc.ClientConn
	client pb.RentServiceClient
}

func New(addr string) (*Client, error) {
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, fmt.Errorf("grpc.NewClient %s: %w", addr, err)
	}
	return &Client{conn: conn, client: pb.NewRentServiceClient(conn)}, nil
}

func (c *Client) Close() error {
	return c.conn.Close()
}

// ─── Public (no auth) ────────────────────────────────────────────────────────

func (c *Client) GetCategories(ctx context.Context, req *pb.GetCategoriesRequest) (*pb.GetCategoriesResponse, error) {
	resp, err := c.client.GetCategories(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("RentService.GetCategories: %w", err)
	}
	return resp, nil
}

func (c *Client) GetListing(ctx context.Context, listingID, lang string) (*pb.ListingResponse, error) {
	resp, err := c.client.GetListing(ctx, &pb.GetListingRequest{ListingId: listingID, Lang: &lang})
	if err != nil {
		return nil, fmt.Errorf("RentService.GetListing: %w", err)
	}
	return resp, nil
}

func (c *Client) SearchListings(ctx context.Context, req *pb.SearchListingsRequest) (*pb.SearchListingsResponse, error) {
	resp, err := c.client.SearchListings(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("RentService.SearchListings: %w", err)
	}
	return resp, nil
}

func (c *Client) GetAvailableSlots(ctx context.Context, listingID, date string) (*pb.GetAvailableSlotsResponse, error) {
	resp, err := c.client.GetAvailableSlots(ctx, &pb.GetAvailableSlotsRequest{ListingId: listingID, Date: date})
	if err != nil {
		return nil, fmt.Errorf("RentService.GetAvailableSlots: %w", err)
	}
	return resp, nil
}

func (c *Client) GetListingCalendar(ctx context.Context, listingID string, year, month int32) (*pb.GetListingCalendarResponse, error) {
	resp, err := c.client.GetListingCalendar(ctx, &pb.GetListingCalendarRequest{ListingId: listingID, Year: year, Month: month})
	if err != nil {
		return nil, fmt.Errorf("RentService.GetListingCalendar: %w", err)
	}
	return resp, nil
}

func (c *Client) GetListingReviews(ctx context.Context, req *pb.GetListingReviewsRequest) (*pb.GetReviewsResponse, error) {
	resp, err := c.client.GetListingReviews(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("RentService.GetListingReviews: %w", err)
	}
	return resp, nil
}

func (c *Client) GetUserReviews(ctx context.Context, req *pb.GetUserReviewsRequest) (*pb.GetReviewsResponse, error) {
	resp, err := c.client.GetUserReviews(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("RentService.GetUserReviews: %w", err)
	}
	return resp, nil
}

// ─── Protected (requires access_token) ───────────────────────────────────────

func (c *Client) CreateListing(ctx context.Context, token string, req *pb.CreateListingRequest) (*pb.ListingResponse, error) {
	resp, err := c.client.CreateListing(withToken(ctx, token), req)
	if err != nil {
		return nil, fmt.Errorf("RentService.CreateListing: %w", err)
	}
	return resp, nil
}

func (c *Client) UpdateListing(ctx context.Context, token string, req *pb.UpdateListingRequest) (*pb.ListingResponse, error) {
	resp, err := c.client.UpdateListing(withToken(ctx, token), req)
	if err != nil {
		return nil, fmt.Errorf("RentService.UpdateListing: %w", err)
	}
	return resp, nil
}

func (c *Client) DeleteListing(ctx context.Context, token, listingID string) error {
	_, err := c.client.DeleteListing(withToken(ctx, token), &pb.DeleteListingRequest{ListingId: listingID})
	if err != nil {
		return fmt.Errorf("RentService.DeleteListing: %w", err)
	}
	return nil
}

func (c *Client) GetMyListings(ctx context.Context, token string, req *pb.GetMyListingsRequest) (*pb.SearchListingsResponse, error) {
	resp, err := c.client.GetMyListings(withToken(ctx, token), req)
	if err != nil {
		return nil, fmt.Errorf("RentService.GetMyListings: %w", err)
	}
	return resp, nil
}

func (c *Client) PauseListing(ctx context.Context, token, listingID, lang string) (*pb.ListingResponse, error) {
	resp, err := c.client.PauseListing(withToken(ctx, token), &pb.PauseListingRequest{ListingId: listingID, Lang: &lang})
	if err != nil {
		return nil, fmt.Errorf("RentService.PauseListing: %w", err)
	}
	return resp, nil
}

func (c *Client) ResumeListing(ctx context.Context, token, listingID, lang string) (*pb.ListingResponse, error) {
	resp, err := c.client.ResumeListing(withToken(ctx, token), &pb.ResumeListingRequest{ListingId: listingID, Lang: &lang})
	if err != nil {
		return nil, fmt.Errorf("RentService.ResumeListing: %w", err)
	}
	return resp, nil
}

func (c *Client) UploadListingPhoto(ctx context.Context, token string, req *pb.UploadListingPhotoRequest) (*pb.UploadListingMediaResponse, error) {
	resp, err := c.client.UploadListingPhoto(withToken(ctx, token), req)
	if err != nil {
		return nil, fmt.Errorf("RentService.UploadListingPhoto: %w", err)
	}
	return resp, nil
}

func (c *Client) GetListingVideoUploadURL(ctx context.Context, token, listingID string) (*pb.GetListingVideoUploadURLResponse, error) {
	resp, err := c.client.GetListingVideoUploadURL(withToken(ctx, token), &pb.GetListingVideoUploadURLRequest{ListingId: listingID})
	if err != nil {
		return nil, fmt.Errorf("RentService.GetListingVideoUploadURL: %w", err)
	}
	return resp, nil
}

func (c *Client) ConfirmListingVideoUpload(ctx context.Context, token string, req *pb.ConfirmListingVideoUploadRequest) (*pb.UploadListingMediaResponse, error) {
	resp, err := c.client.ConfirmListingVideoUpload(withToken(ctx, token), req)
	if err != nil {
		return nil, fmt.Errorf("RentService.ConfirmListingVideoUpload: %w", err)
	}
	return resp, nil
}

func (c *Client) DeleteListingMedia(ctx context.Context, token, mediaID string) error {
	_, err := c.client.DeleteListingMedia(withToken(ctx, token), &pb.DeleteListingMediaRequest{MediaId: mediaID})
	if err != nil {
		return fmt.Errorf("RentService.DeleteListingMedia: %w", err)
	}
	return nil
}

func (c *Client) ReorderListingMedia(ctx context.Context, token string, req *pb.ReorderListingMediaRequest) error {
	_, err := c.client.ReorderListingMedia(withToken(ctx, token), req)
	if err != nil {
		return fmt.Errorf("RentService.ReorderListingMedia: %w", err)
	}
	return nil
}

func (c *Client) SetAvailability(ctx context.Context, token string, req *pb.SetAvailabilityRequest) error {
	_, err := c.client.SetAvailability(withToken(ctx, token), req)
	if err != nil {
		return fmt.Errorf("RentService.SetAvailability: %w", err)
	}
	return nil
}

func (c *Client) CreateBooking(ctx context.Context, token string, req *pb.CreateBookingRequest) (*pb.BookingResponse, error) {
	resp, err := c.client.CreateBooking(withToken(ctx, token), req)
	if err != nil {
		return nil, fmt.Errorf("RentService.CreateBooking: %w", err)
	}
	return resp, nil
}

func (c *Client) GetBooking(ctx context.Context, token, bookingID string) (*pb.BookingResponse, error) {
	resp, err := c.client.GetBooking(withToken(ctx, token), &pb.GetBookingRequest{BookingId: bookingID})
	if err != nil {
		return nil, fmt.Errorf("RentService.GetBooking: %w", err)
	}
	return resp, nil
}

func (c *Client) GetRenterBookings(ctx context.Context, token string, req *pb.GetRenterBookingsRequest) (*pb.GetBookingsResponse, error) {
	resp, err := c.client.GetRenterBookings(withToken(ctx, token), req)
	if err != nil {
		return nil, fmt.Errorf("RentService.GetRenterBookings: %w", err)
	}
	return resp, nil
}

func (c *Client) GetOwnerBookings(ctx context.Context, token string, req *pb.GetOwnerBookingsRequest) (*pb.GetBookingsResponse, error) {
	resp, err := c.client.GetOwnerBookings(withToken(ctx, token), req)
	if err != nil {
		return nil, fmt.Errorf("RentService.GetOwnerBookings: %w", err)
	}
	return resp, nil
}

func (c *Client) GetListingBookings(ctx context.Context, token string, req *pb.GetListingBookingsRequest) (*pb.GetBookingsResponse, error) {
	resp, err := c.client.GetListingBookings(withToken(ctx, token), req)
	if err != nil {
		return nil, fmt.Errorf("RentService.GetListingBookings: %w", err)
	}
	return resp, nil
}

func (c *Client) ApproveBooking(ctx context.Context, token, bookingID string) (*pb.BookingResponse, error) {
	resp, err := c.client.ApproveBooking(withToken(ctx, token), &pb.ApproveBookingRequest{BookingId: bookingID})
	if err != nil {
		return nil, fmt.Errorf("RentService.ApproveBooking: %w", err)
	}
	return resp, nil
}

func (c *Client) RejectBooking(ctx context.Context, token string, req *pb.RejectBookingRequest) (*pb.BookingResponse, error) {
	resp, err := c.client.RejectBooking(withToken(ctx, token), req)
	if err != nil {
		return nil, fmt.Errorf("RentService.RejectBooking: %w", err)
	}
	return resp, nil
}

func (c *Client) CancelBooking(ctx context.Context, token string, req *pb.CancelBookingRequest) (*pb.BookingResponse, error) {
	resp, err := c.client.CancelBooking(withToken(ctx, token), req)
	if err != nil {
		return nil, fmt.Errorf("RentService.CancelBooking: %w", err)
	}
	return resp, nil
}

func (c *Client) RequestExtension(ctx context.Context, token, bookingID, newEndTime string) (*pb.BookingExtensionResponse, error) {
	resp, err := c.client.RequestExtension(withToken(ctx, token), &pb.RequestExtensionRequest{
		BookingId:  bookingID,
		NewEndTime: newEndTime,
	})
	if err != nil {
		return nil, fmt.Errorf("RentService.RequestExtension: %w", err)
	}
	return resp, nil
}

func (c *Client) ApproveExtension(ctx context.Context, token, bookingID string) (*pb.BookingResponse, error) {
	resp, err := c.client.ApproveExtension(withToken(ctx, token), &pb.ExtensionActionRequest{BookingId: bookingID})
	if err != nil {
		return nil, fmt.Errorf("RentService.ApproveExtension: %w", err)
	}
	return resp, nil
}

func (c *Client) RejectExtension(ctx context.Context, token, bookingID string) (*pb.BookingExtensionResponse, error) {
	resp, err := c.client.RejectExtension(withToken(ctx, token), &pb.ExtensionActionRequest{BookingId: bookingID})
	if err != nil {
		return nil, fmt.Errorf("RentService.RejectExtension: %w", err)
	}
	return resp, nil
}

func (c *Client) MarkNoShow(ctx context.Context, token, bookingID string) (*pb.BookingResponse, error) {
	resp, err := c.client.MarkNoShow(withToken(ctx, token), &pb.MarkNoShowRequest{BookingId: bookingID})
	if err != nil {
		return nil, fmt.Errorf("RentService.MarkNoShow: %w", err)
	}
	return resp, nil
}

func (c *Client) CreateReview(ctx context.Context, token string, req *pb.CreateReviewRequest) (*pb.ReviewResponse, error) {
	resp, err := c.client.CreateReview(withToken(ctx, token), req)
	if err != nil {
		return nil, fmt.Errorf("RentService.CreateReview: %w", err)
	}
	return resp, nil
}

// Ping проверяет связь с сервисом (вызывает публичный GetCategories).
func (c *Client) Ping(ctx context.Context) error {
	_, err := c.client.GetCategories(ctx, &pb.GetCategoriesRequest{})
	return err
}

// ─── Admin методы (без JWT — publicMethods в Rent Service) ───────────────────

func (c *Client) AdminGetListing(ctx context.Context, listingID string) (*pb.ListingResponse, error) {
	resp, err := c.client.AdminGetListing(ctx, &pb.GetListingRequest{ListingId: listingID})
	if err != nil {
		return nil, fmt.Errorf("RentService.AdminGetListing: %w", err)
	}
	return resp, nil
}

func (c *Client) AdminListListings(ctx context.Context, limit, offset int32) (*pb.AdminListListingsResponse, error) {
	resp, err := c.client.AdminListListings(ctx, &pb.AdminListRequest{Limit: limit, Offset: offset})
	if err != nil {
		return nil, fmt.Errorf("RentService.AdminListListings: %w", err)
	}
	return resp, nil
}

func (c *Client) AdminGetBooking(ctx context.Context, bookingID string) (*pb.BookingResponse, error) {
	resp, err := c.client.AdminGetBooking(ctx, &pb.GetBookingRequest{BookingId: bookingID})
	if err != nil {
		return nil, fmt.Errorf("RentService.AdminGetBooking: %w", err)
	}
	return resp, nil
}

func (c *Client) AdminListBookings(ctx context.Context, limit, offset int32, status *string) (*pb.AdminListBookingsResponse, error) {
	resp, err := c.client.AdminListBookings(ctx, &pb.AdminListBookingsRequest{Limit: limit, Offset: offset, Status: status})
	if err != nil {
		return nil, fmt.Errorf("RentService.AdminListBookings: %w", err)
	}
	return resp, nil
}

func (c *Client) AdminGetCategoriesWithCount(ctx context.Context) (*pb.AdminCategoriesWithCountResponse, error) {
	resp, err := c.client.AdminGetCategoriesWithCount(ctx, &emptypb.Empty{})
	if err != nil {
		return nil, fmt.Errorf("RentService.AdminGetCategoriesWithCount: %w", err)
	}
	return resp, nil
}

func (c *Client) AdminCreateCategory(ctx context.Context, req *pb.AdminCategoryRequest) (*pb.AdminCategoryWithCount, error) {
	resp, err := c.client.AdminCreateCategory(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("RentService.AdminCreateCategory: %w", err)
	}
	return resp, nil
}

func (c *Client) AdminUpdateCategory(ctx context.Context, req *pb.AdminUpdateCategoryRequest) (*pb.AdminCategoryWithCount, error) {
	resp, err := c.client.AdminUpdateCategory(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("RentService.AdminUpdateCategory: %w", err)
	}
	return resp, nil
}

func (c *Client) AdminMigrateAndDeleteCategory(ctx context.Context, fromID, toID int32) (*pb.AdminMigrateCategoryResponse, error) {
	resp, err := c.client.AdminMigrateAndDeleteCategory(ctx, &pb.AdminMigrateCategoryRequest{FromId: fromID, ToId: toID})
	if err != nil {
		return nil, fmt.Errorf("RentService.AdminMigrateAndDeleteCategory: %w", err)
	}
	return resp, nil
}

func (c *Client) AdminGetRentStats(ctx context.Context) (*pb.AdminRentStatsResponse, error) {
	resp, err := c.client.AdminGetRentStats(ctx, &emptypb.Empty{})
	if err != nil {
		return nil, fmt.Errorf("RentService.AdminGetRentStats: %w", err)
	}
	return resp, nil
}

func (c *Client) AdminDeleteListing(ctx context.Context, listingID string) error {
	_, err := c.client.AdminDeleteListing(ctx, &pb.AdminListingIDRequest{ListingId: listingID})
	if err != nil {
		return fmt.Errorf("RentService.AdminDeleteListing: %w", err)
	}
	return nil
}

func (c *Client) AdminPauseUserListings(ctx context.Context, userID string) (int64, error) {
	resp, err := c.client.AdminPauseUserListings(ctx, &pb.AdminOwnerRequest{UserId: userID})
	if err != nil {
		return 0, fmt.Errorf("RentService.AdminPauseUserListings: %w", err)
	}
	return resp.Count, nil
}

func (c *Client) AdminCancelUserBookings(ctx context.Context, userID string) (int64, error) {
	resp, err := c.client.AdminCancelUserBookings(ctx, &pb.AdminOwnerRequest{UserId: userID})
	if err != nil {
		return 0, fmt.Errorf("RentService.AdminCancelUserBookings: %w", err)
	}
	return resp.Count, nil
}

func (c *Client) AdminListReviews(ctx context.Context, limit, offset int32) (*pb.AdminListReviewsResponse, error) {
	resp, err := c.client.AdminListReviews(ctx, &pb.AdminListRequest{Limit: limit, Offset: offset})
	if err != nil {
		return nil, fmt.Errorf("RentService.AdminListReviews: %w", err)
	}
	return resp, nil
}

func (c *Client) AdminDeleteReview(ctx context.Context, reviewID string) error {
	_, err := c.client.AdminDeleteReview(ctx, &pb.AdminReviewIDRequest{ReviewId: reviewID})
	if err != nil {
		return fmt.Errorf("RentService.AdminDeleteReview: %w", err)
	}
	return nil
}

// withToken добавляет Bearer токен в gRPC-метаданные.
func withToken(ctx context.Context, token string) context.Context {
	return metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+token)
}
