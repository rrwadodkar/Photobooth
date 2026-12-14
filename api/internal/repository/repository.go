package repository

import (
	"context"
	"time"

	"photobooth-api/internal/domain"

	"github.com/google/uuid"
)

type Repository interface {
	GetPhotoByID(ctx context.Context, id uuid.UUID) (*domain.Photo, error)
	FindPhotoByHash(ctx context.Context, userID uuid.UUID, fileHash string) (*domain.Photo, error)
	UpdatePhotoMetadata(ctx context.Context, photo *domain.Photo) error
	UpdatePhotoFile(ctx context.Context, photoID, userID uuid.UUID, filePath, fileHash string, metadata map[string]interface{}, updatedAt time.Time) error
	CreatePhoto(ctx context.Context, photo *domain.Photo) error
	ListPhotosByUser(ctx context.Context, userID uuid.UUID) ([]*domain.Photo, error)
	ListFilePathsWithPrefix(ctx context.Context, prefix string) ([]string, error)
	GetPhotosByAlbumID(ctx context.Context, albumID uuid.UUID) ([]*domain.Photo, error)
	DeletePhoto(ctx context.Context, id, userID uuid.UUID) error
	SoftDeletePhoto(ctx context.Context, id, userID uuid.UUID) error
	RestorePhoto(ctx context.Context, id, userID uuid.UUID) error
	ListTrashedPhotos(ctx context.Context, userID uuid.UUID) ([]*domain.Photo, error)
	DeleteExpiredTrashedPhotos(ctx context.Context, cutoff time.Time) ([]*domain.Photo, error)
	SetPhotoFavorite(ctx context.Context, id, userID uuid.UUID, favorite bool) error
	MovePhotosToAlbum(ctx context.Context, userID uuid.UUID, photoIDs []uuid.UUID, albumID uuid.UUID) error
	SearchPhotos(ctx context.Context, userID uuid.UUID, filter domain.PhotoSearchFilter) ([]*domain.Photo, error)
	ListPhotosNeedingMetadata(ctx context.Context, userID uuid.UUID) ([]*domain.Photo, error)
	ListPhotosNeedingMetadataBatch(ctx context.Context, limit int) ([]*domain.Photo, error)
	ListPhotosWithAITags(ctx context.Context) ([]*domain.Photo, error)
	UpdatePhotoTags(ctx context.Context, photoID uuid.UUID, tags []string) error
	ListPhotosNeedingFaceScan(ctx context.Context, limit int) ([]*domain.Photo, error)
	MarkPhotoFaceScanned(ctx context.Context, photoID uuid.UUID) error
	ListUsersWithFaceMatchBacklog(ctx context.Context) ([]uuid.UUID, error)
	ListSpamPhotos(ctx context.Context, userID uuid.UUID) ([]*domain.Photo, error)
	UpdatePhotoSpamStatus(ctx context.Context, userID uuid.UUID, photoIDs []uuid.UUID, status, reason string) (int, error)
	ScanSpamCandidates(ctx context.Context, userID uuid.UUID) ([]domain.SpamScanRow, error)
	ListUsersWithPhotos(ctx context.Context) ([]uuid.UUID, error)

	CreateUploadSession(ctx context.Context, sess *domain.UploadSession) error
	GetUploadSession(ctx context.Context, id, userID uuid.UUID) (*domain.UploadSession, error)
	UpdateUploadSessionProgress(ctx context.Context, id, userID uuid.UUID, uploadedBytes int64, status string) error
	DeleteUploadSession(ctx context.Context, id, userID uuid.UUID) error

	CreateTrip(ctx context.Context, trip *domain.Trip) error
	ListTrips(ctx context.Context, userID uuid.UUID) ([]*domain.Trip, error)
	GetTrip(ctx context.Context, id, userID uuid.UUID) (*domain.Trip, error)
	UpdateTripAlbum(ctx context.Context, id, userID uuid.UUID, albumID *uuid.UUID) error
	DeleteTrip(ctx context.Context, id, userID uuid.UUID) error

	CreatePerson(ctx context.Context, person *domain.Person) error
	GetPerson(ctx context.Context, id, userID uuid.UUID) (*domain.Person, error)
	ListPeople(ctx context.Context, userID uuid.UUID) ([]*domain.Person, error)
	UpdatePerson(ctx context.Context, id, userID uuid.UUID, name string) (*domain.Person, error)
	DeletePerson(ctx context.Context, id, userID uuid.UUID) error
	MergePeople(ctx context.Context, userID, sourceID, targetID uuid.UUID) error

	CreatePhotoTag(ctx context.Context, tag *domain.PhotoTag) error
	ListTagsByPhoto(ctx context.Context, photoID uuid.UUID) ([]*domain.PhotoTag, error)
	DeletePhotoTag(ctx context.Context, id, userID uuid.UUID) error

	// Album methods
	CreateAlbum(ctx context.Context, album *domain.Album) error
	GetAlbumsByUserID(ctx context.Context, userID uuid.UUID) ([]*domain.Album, error)
	GetAlbumByID(ctx context.Context, id uuid.UUID) (*domain.Album, error)
	UpdateAlbum(ctx context.Context, album *domain.Album) error
	DeleteAlbum(ctx context.Context, albumID uuid.UUID, userID uuid.UUID) error

	// Album share methods
	CreateAlbumShare(ctx context.Context, share *domain.AlbumShare) error
	GetAlbumShareByToken(ctx context.Context, token string) (*domain.AlbumShare, error)
	ListAlbumShares(ctx context.Context, albumID, userID uuid.UUID) ([]*domain.AlbumShare, error)
	DeleteAlbumShare(ctx context.Context, albumID, userID uuid.UUID) error

	// User methods
	GetUserByID(ctx context.Context, id uuid.UUID) (*domain.User, error)
	GetUserByUsername(ctx context.Context, username string) (*domain.User, error)
	CreateUser(ctx context.Context, user *domain.User) error
	GetUserByLogin(ctx context.Context, identifier string) (*domain.User, error)
	UpdateUserLibraryFolder(ctx context.Context, userID uuid.UUID, folder string) error

	// Face methods
	ListPersonFaces(ctx context.Context, userID uuid.UUID) ([]*domain.PersonFace, error)
	ReplaceDetectedFaces(ctx context.Context, photoID uuid.UUID, faces []domain.DetectedFace) error
	ListDetectedFaces(ctx context.Context, photoID uuid.UUID) ([]*domain.DetectedFace, error)
	ListUnidentifiedDetectedFaces(ctx context.Context, userID uuid.UUID) ([]*domain.DetectedFace, error)
	GetDetectedFace(ctx context.Context, id uuid.UUID, userID uuid.UUID) (*domain.DetectedFace, error)
	SetDetectedFaceMatch(ctx context.Context, faceID uuid.UUID, personID uuid.UUID) error
	AddPersonFace(ctx context.Context, pf *domain.PersonFace) error
	GetPersonAvatarSource(ctx context.Context, personID, userID uuid.UUID) (string, [4]float64, error)

	// People methods
	ListPhotosByPerson(ctx context.Context, personID, userID uuid.UUID) ([]*domain.Photo, error)

	// AI inference settings
	GetAISettings(ctx context.Context, userID uuid.UUID) (*domain.AISettings, error)
	UpsertAISettings(ctx context.Context, settings *domain.AISettings) error

	// Memory video reels
	CreateMemoryVideo(ctx context.Context, mv *domain.MemoryVideo) error
	GetMemoryVideoByID(ctx context.Context, id, userID uuid.UUID) (*domain.MemoryVideo, error)
	ListMemoryVideosByUser(ctx context.Context, userID uuid.UUID) ([]*domain.MemoryVideo, error)
	UpdateMemoryVideo(ctx context.Context, mv *domain.MemoryVideo) error
	DeleteMemoryVideo(ctx context.Context, id, userID uuid.UUID) error

	// Family methods
	CreateFamily(ctx context.Context, family *domain.Family) error
	ListFamilies(ctx context.Context, userID uuid.UUID) ([]*domain.Family, error)
	GetFamily(ctx context.Context, id, userID uuid.UUID) (*domain.Family, error)
	DeleteFamily(ctx context.Context, id, userID uuid.UUID) error
	AddPersonToFamily(ctx context.Context, userID, familyID, personID uuid.UUID) error
	RemovePersonFromFamily(ctx context.Context, userID, familyID, personID uuid.UUID) error
	ListPhotosByFamily(ctx context.Context, userID, familyID uuid.UUID) ([]*domain.Photo, error)

	// FamilyGroup methods
	CreateFamilyGroup(ctx context.Context, group *domain.FamilyGroup) error
	ListFamilyGroups(ctx context.Context, userID uuid.UUID) ([]*domain.FamilyGroup, error)
	GetFamilyGroup(ctx context.Context, id, userID uuid.UUID) (*domain.FamilyGroup, error)
	DeleteFamilyGroup(ctx context.Context, id, userID uuid.UUID) error
	AddFamilyToGroup(ctx context.Context, userID, groupID, familyID uuid.UUID) error
	RemoveFamilyFromGroup(ctx context.Context, userID, groupID, familyID uuid.UUID) error
	ListPhotosByFamilyGroup(ctx context.Context, userID, groupID uuid.UUID) ([]*domain.Photo, error)
}
