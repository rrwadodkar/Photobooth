package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/gorilla/mux"

	"photobooth-api/internal/domain"
	"photobooth-api/internal/repository"
	"photobooth-api/internal/service"
)

var errStubNotFound = errors.New("not found")

type familyHandlerStubRepo struct {
	repository.Repository
	families  map[uuid.UUID]*domain.Family
	groups    map[uuid.UUID]*domain.FamilyGroup
	people    map[uuid.UUID]*domain.Person
	photos    map[uuid.UUID]*domain.Photo
	photoTags map[uuid.UUID][]uuid.UUID
}

func newFamilyHandlerStubRepo(userID uuid.UUID) *familyHandlerStubRepo {
	p1 := &domain.Person{ID: uuid.New(), UserID: userID, Name: "Alice"}
	p2 := &domain.Person{ID: uuid.New(), UserID: userID, Name: "Bob"}
	ph1 := &domain.Photo{
		ID:       uuid.New(),
		UserID:   userID,
		FilePath: "alice.jpg",
		Metadata: map[string]interface{}{"title": "Alice Photo"},
		Status:   "completed",
	}
	ph2 := &domain.Photo{
		ID:       uuid.New(),
		UserID:   userID,
		FilePath: "bob.jpg",
		Metadata: map[string]interface{}{"title": "Bob Photo"},
		Status:   "completed",
	}
	return &familyHandlerStubRepo{
		families: make(map[uuid.UUID]*domain.Family),
		groups:   make(map[uuid.UUID]*domain.FamilyGroup),
		people:   map[uuid.UUID]*domain.Person{p1.ID: p1, p2.ID: p2},
		photos:   map[uuid.UUID]*domain.Photo{ph1.ID: ph1, ph2.ID: ph2},
		photoTags: map[uuid.UUID][]uuid.UUID{
			ph1.ID: {p1.ID},
			ph2.ID: {p2.ID},
		},
	}
}

func (r *familyHandlerStubRepo) CreateFamily(ctx context.Context, family *domain.Family) error {
	cp := *family
	cp.MemberIDs = append([]uuid.UUID(nil), family.MemberIDs...)
	cp.Members = []*domain.Person{}
	r.families[cp.ID] = &cp
	return nil
}

func (r *familyHandlerStubRepo) ListFamilies(ctx context.Context, userID uuid.UUID) ([]*domain.Family, error) {
	var out []*domain.Family
	for _, f := range r.families {
		if f.UserID == userID {
			out = append(out, f)
		}
	}
	return out, nil
}

func (r *familyHandlerStubRepo) GetFamily(ctx context.Context, id, userID uuid.UUID) (*domain.Family, error) {
	f, ok := r.families[id]
	if !ok || f.UserID != userID {
		return nil, errStubNotFound
	}
	return f, nil
}

func (r *familyHandlerStubRepo) DeleteFamily(ctx context.Context, id, userID uuid.UUID) error {
	f, ok := r.families[id]
	if !ok || f.UserID != userID {
		return errStubNotFound
	}
	delete(r.families, id)
	return nil
}

func (r *familyHandlerStubRepo) AddPersonToFamily(ctx context.Context, userID, familyID, personID uuid.UUID) error {
	f, ok := r.families[familyID]
	if !ok || f.UserID != userID {
		return errStubNotFound
	}
	p, ok := r.people[personID]
	if !ok || p.UserID != userID {
		return errStubNotFound
	}
	for _, id := range f.MemberIDs {
		if id == personID {
			return nil
		}
	}
	f.MemberIDs = append(f.MemberIDs, personID)
	f.Members = append(f.Members, p)
	return nil
}

func (r *familyHandlerStubRepo) RemovePersonFromFamily(ctx context.Context, userID, familyID, personID uuid.UUID) error {
	f, ok := r.families[familyID]
	if !ok || f.UserID != userID {
		return errStubNotFound
	}
	var ids []uuid.UUID
	var members []*domain.Person
	for _, m := range f.Members {
		if m.ID != personID {
			ids = append(ids, m.ID)
			members = append(members, m)
		}
	}
	f.MemberIDs = ids
	f.Members = members
	return nil
}

func (r *familyHandlerStubRepo) ListPhotosByFamily(ctx context.Context, userID, familyID uuid.UUID) ([]*domain.Photo, error) {
	f, ok := r.families[familyID]
	if !ok || f.UserID != userID {
		return nil, errStubNotFound
	}
	memberSet := make(map[uuid.UUID]bool)
	for _, id := range f.MemberIDs {
		memberSet[id] = true
	}
	var out []*domain.Photo
	for pid, tags := range r.photoTags {
		for _, tid := range tags {
			if memberSet[tid] {
				out = append(out, r.photos[pid])
				break
			}
		}
	}
	return out, nil
}

func TestFamilyHandlers_CRUDMembersAndPhotos(t *testing.T) {
	userID := uuid.New()
	repo := newFamilyHandlerStubRepo(userID)
	h := &Handler{
		FamilyService: service.NewFamilyService(repo),
	}

	var aliceID uuid.UUID
	for id, p := range repo.people {
		if p.Name == "Alice" {
			aliceID = id
		}
	}

	// Empty name rejected
	badReq := httptest.NewRequest(http.MethodPost, "/api/v1/families", bytes.NewBufferString(`{"name":"  "}`))
	badReq = badReq.WithContext(context.WithValue(badReq.Context(), userIDContextKey, userID))
	badRec := httptest.NewRecorder()
	h.CreateFamilyHandler(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for blank family name, got %d", badRec.Code)
	}

	// Create family
	createBody, _ := json.Marshal(map[string]any{
		"name":        "Miller Family",
		"description": "Home",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/families", bytes.NewReader(createBody))
	req = req.WithContext(context.WithValue(req.Context(), userIDContextKey, userID))
	rec := httptest.NewRecorder()
	h.CreateFamilyHandler(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("CreateFamily status = %d body = %s", rec.Code, rec.Body.String())
	}

	var created domain.Family
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.Name != "Miller Family" {
		t.Fatalf("unexpected family name %q", created.Name)
	}

	// Add Alice as member
	addBody, _ := json.Marshal(map[string]string{"person_id": aliceID.String()})
	addReq := httptest.NewRequest(http.MethodPost, "/api/v1/families/"+created.ID.String()+"/members", bytes.NewReader(addBody))
	addReq = mux.SetURLVars(addReq, map[string]string{"id": created.ID.String()})
	addReq = addReq.WithContext(context.WithValue(addReq.Context(), userIDContextKey, userID))
	addRec := httptest.NewRecorder()
	h.AddFamilyMemberHandler(addRec, addReq)
	if addRec.Code != http.StatusOK {
		t.Fatalf("AddFamilyMember status = %d body = %s", addRec.Code, addRec.Body.String())
	}

	// Get family detail & photos -> should return 1 photo (Alice Photo), not Bob Photo
	getReq := httptest.NewRequest(http.MethodGet, "/api/v1/families/"+created.ID.String(), nil)
	getReq = mux.SetURLVars(getReq, map[string]string{"id": created.ID.String()})
	getReq = getReq.WithContext(context.WithValue(getReq.Context(), userIDContextKey, userID))
	getRec := httptest.NewRecorder()
	h.GetFamilyHandler(getRec, getReq)
	if getRec.Code != http.StatusOK {
		t.Fatalf("GetFamily status = %d body = %s", getRec.Code, getRec.Body.String())
	}
	var detail struct {
		Family domain.Family  `json:"family"`
		Photos []domain.Photo `json:"photos"`
	}
	if err := json.Unmarshal(getRec.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if len(detail.Family.Members) != 1 || detail.Family.Members[0].Name != "Alice" {
		t.Fatalf("expected 1 member Alice, got %+v", detail.Family.Members)
	}
	if len(detail.Photos) != 1 || detail.Photos[0].Metadata["title"] != "Alice Photo" {
		t.Fatalf("expected 1 photo titled Alice Photo, got %+v", detail.Photos)
	}

	// Remove Alice -> 0 photos
	rmReq := httptest.NewRequest(http.MethodDelete, "/api/v1/families/"+created.ID.String()+"/members/"+aliceID.String(), nil)
	rmReq = mux.SetURLVars(rmReq, map[string]string{"id": created.ID.String(), "personID": aliceID.String()})
	rmReq = rmReq.WithContext(context.WithValue(rmReq.Context(), userIDContextKey, userID))
	rmRec := httptest.NewRecorder()
	h.RemoveFamilyMemberHandler(rmRec, rmReq)
	if rmRec.Code != http.StatusOK {
		t.Fatalf("RemoveFamilyMember status = %d", rmRec.Code)
	}

	photosReq := httptest.NewRequest(http.MethodGet, "/api/v1/families/"+created.ID.String()+"/photos", nil)
	photosReq = mux.SetURLVars(photosReq, map[string]string{"id": created.ID.String()})
	photosReq = photosReq.WithContext(context.WithValue(photosReq.Context(), userIDContextKey, userID))
	photosRec := httptest.NewRecorder()
	h.ListFamilyPhotosHandler(photosRec, photosReq)
	if photosRec.Code != http.StatusOK {
		t.Fatalf("ListFamilyPhotos status = %d", photosRec.Code)
	}
	var remPhotos []domain.Photo
	_ = json.Unmarshal(photosRec.Body.Bytes(), &remPhotos)
	if len(remPhotos) != 0 {
		t.Fatalf("expected 0 photos after removing Alice, got %d", len(remPhotos))
	}

	// Delete family
	delReq := httptest.NewRequest(http.MethodDelete, "/api/v1/families/"+created.ID.String(), nil)
	delReq = mux.SetURLVars(delReq, map[string]string{"id": created.ID.String()})
	delReq = delReq.WithContext(context.WithValue(delReq.Context(), userIDContextKey, userID))
	delRec := httptest.NewRecorder()
	h.DeleteFamilyHandler(delRec, delReq)
	if delRec.Code != http.StatusOK {
		t.Fatalf("DeleteFamily status = %d", delRec.Code)
	}
}

func (r *familyHandlerStubRepo) CreateFamilyGroup(ctx context.Context, group *domain.FamilyGroup) error {
	cp := *group
	cp.FamilyIDs = append([]uuid.UUID(nil), group.FamilyIDs...)
	cp.Families = []*domain.Family{}
	r.groups[cp.ID] = &cp
	return nil
}

func (r *familyHandlerStubRepo) ListFamilyGroups(ctx context.Context, userID uuid.UUID) ([]*domain.FamilyGroup, error) {
	var out []*domain.FamilyGroup
	for _, g := range r.groups {
		if g.UserID == userID {
			out = append(out, g)
		}
	}
	return out, nil
}

func (r *familyHandlerStubRepo) GetFamilyGroup(ctx context.Context, id, userID uuid.UUID) (*domain.FamilyGroup, error) {
	g, ok := r.groups[id]
	if !ok || g.UserID != userID {
		return nil, errStubNotFound
	}
	return g, nil
}

func (r *familyHandlerStubRepo) DeleteFamilyGroup(ctx context.Context, id, userID uuid.UUID) error {
	g, ok := r.groups[id]
	if !ok || g.UserID != userID {
		return errStubNotFound
	}
	delete(r.groups, id)
	return nil
}

func (r *familyHandlerStubRepo) AddFamilyToGroup(ctx context.Context, userID, groupID, familyID uuid.UUID) error {
	g, ok := r.groups[groupID]
	if !ok || g.UserID != userID {
		return errStubNotFound
	}
	f, ok := r.families[familyID]
	if !ok || f.UserID != userID {
		return errStubNotFound
	}
	for _, id := range g.FamilyIDs {
		if id == familyID {
			return nil
		}
	}
	g.FamilyIDs = append(g.FamilyIDs, familyID)
	g.Families = append(g.Families, f)
	return nil
}

func (r *familyHandlerStubRepo) RemoveFamilyFromGroup(ctx context.Context, userID, groupID, familyID uuid.UUID) error {
	g, ok := r.groups[groupID]
	if !ok || g.UserID != userID {
		return errStubNotFound
	}
	var ids []uuid.UUID
	var fams []*domain.Family
	for _, f := range g.Families {
		if f.ID != familyID {
			ids = append(ids, f.ID)
			fams = append(fams, f)
		}
	}
	g.FamilyIDs = ids
	g.Families = fams
	return nil
}

func (r *familyHandlerStubRepo) ListPhotosByFamilyGroup(ctx context.Context, userID, groupID uuid.UUID) ([]*domain.Photo, error) {
	g, ok := r.groups[groupID]
	if !ok || g.UserID != userID {
		return nil, errStubNotFound
	}
	memberSet := make(map[uuid.UUID]bool)
	for _, f := range g.Families {
		for _, pid := range f.MemberIDs {
			memberSet[pid] = true
		}
	}
	var out []*domain.Photo
	for pid, tags := range r.photoTags {
		for _, tid := range tags {
			if memberSet[tid] {
				out = append(out, r.photos[pid])
				break
			}
		}
	}
	return out, nil
}

func TestFamilyGroupHandlers_CRUDMultipleFamiliesAndPhotos(t *testing.T) {
	userID := uuid.New()
	repo := newFamilyHandlerStubRepo(userID)
	svc := service.NewFamilyService(repo)
	h := &Handler{FamilyService: svc}

	var aliceID, bobID uuid.UUID
	for id, p := range repo.people {
		if p.Name == "Alice" {
			aliceID = id
		} else if p.Name == "Bob" {
			bobID = id
		}
	}

	famA, err := svc.CreateFamily(context.Background(), userID, "Family A", "", []uuid.UUID{aliceID})
	if err != nil {
		t.Fatal(err)
	}
	famB, err := svc.CreateFamily(context.Background(), userID, "Family B", "", []uuid.UUID{bobID})
	if err != nil {
		t.Fatal(err)
	}

	// Empty group name rejected
	badReq := httptest.NewRequest(http.MethodPost, "/api/v1/family-groups", bytes.NewBufferString(`{"name":""}`))
	badReq = badReq.WithContext(context.WithValue(badReq.Context(), userIDContextKey, userID))
	badRec := httptest.NewRecorder()
	h.CreateFamilyGroupHandler(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty group name, got %d", badRec.Code)
	}

	// Create family group with Family A initially
	createBody, _ := json.Marshal(map[string]any{
		"name":        "Extended Clan",
		"description": "Both branches",
		"family_ids":  []string{famA.ID.String()},
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/family-groups", bytes.NewReader(createBody))
	req = req.WithContext(context.WithValue(req.Context(), userIDContextKey, userID))
	rec := httptest.NewRecorder()
	h.CreateFamilyGroupHandler(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("CreateFamilyGroup status = %d body = %s", rec.Code, rec.Body.String())
	}

	var created domain.FamilyGroup
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if len(created.Families) != 1 || created.Families[0].Name != "Family A" {
		t.Fatalf("expected Family A initially, got %+v", created.Families)
	}

	// Add Family B
	addBody, _ := json.Marshal(map[string]string{"family_id": famB.ID.String()})
	addReq := httptest.NewRequest(http.MethodPost, "/api/v1/family-groups/"+created.ID.String()+"/families", bytes.NewReader(addBody))
	addReq = mux.SetURLVars(addReq, map[string]string{"id": created.ID.String()})
	addReq = addReq.WithContext(context.WithValue(addReq.Context(), userIDContextKey, userID))
	addRec := httptest.NewRecorder()
	h.AddFamilyToGroupHandler(addRec, addReq)
	if addRec.Code != http.StatusOK {
		t.Fatalf("AddFamilyToGroup status = %d body = %s", addRec.Code, addRec.Body.String())
	}

	// Get family group detail & photos -> should include both Family A (Alice Photo) & Family B (Bob Photo)
	getReq := httptest.NewRequest(http.MethodGet, "/api/v1/family-groups/"+created.ID.String(), nil)
	getReq = mux.SetURLVars(getReq, map[string]string{"id": created.ID.String()})
	getReq = getReq.WithContext(context.WithValue(getReq.Context(), userIDContextKey, userID))
	getRec := httptest.NewRecorder()
	h.GetFamilyGroupHandler(getRec, getReq)
	if getRec.Code != http.StatusOK {
		t.Fatalf("GetFamilyGroup status = %d body = %s", getRec.Code, getRec.Body.String())
	}
	var detail struct {
		Group  domain.FamilyGroup `json:"group"`
		Photos []domain.Photo     `json:"photos"`
	}
	if err := json.Unmarshal(getRec.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if len(detail.Group.Families) != 2 {
		t.Fatalf("expected 2 families in group, got %d", len(detail.Group.Families))
	}
	if len(detail.Photos) != 2 {
		t.Fatalf("expected 2 photos across Family A + Family B, got %d", len(detail.Photos))
	}

	// Remove Family B -> only Alice Photo remains
	rmReq := httptest.NewRequest(http.MethodDelete, "/api/v1/family-groups/"+created.ID.String()+"/families/"+famB.ID.String(), nil)
	rmReq = mux.SetURLVars(rmReq, map[string]string{"id": created.ID.String(), "familyID": famB.ID.String()})
	rmReq = rmReq.WithContext(context.WithValue(rmReq.Context(), userIDContextKey, userID))
	rmRec := httptest.NewRecorder()
	h.RemoveFamilyFromGroupHandler(rmRec, rmReq)
	if rmRec.Code != http.StatusOK {
		t.Fatalf("RemoveFamilyFromGroup status = %d", rmRec.Code)
	}

	photosReq := httptest.NewRequest(http.MethodGet, "/api/v1/family-groups/"+created.ID.String()+"/photos", nil)
	photosReq = mux.SetURLVars(photosReq, map[string]string{"id": created.ID.String()})
	photosReq = photosReq.WithContext(context.WithValue(photosReq.Context(), userIDContextKey, userID))
	photosRec := httptest.NewRecorder()
	h.ListFamilyGroupPhotosHandler(photosRec, photosReq)
	var remPhotos []domain.Photo
	_ = json.Unmarshal(photosRec.Body.Bytes(), &remPhotos)
	if len(remPhotos) != 1 || remPhotos[0].Metadata["title"] != "Alice Photo" {
		t.Fatalf("expected only Alice Photo after removing Family B, got %+v", remPhotos)
	}

	// Delete group
	delReq := httptest.NewRequest(http.MethodDelete, "/api/v1/family-groups/"+created.ID.String(), nil)
	delReq = mux.SetURLVars(delReq, map[string]string{"id": created.ID.String()})
	delReq = delReq.WithContext(context.WithValue(delReq.Context(), userIDContextKey, userID))
	delRec := httptest.NewRecorder()
	h.DeleteFamilyGroupHandler(delRec, delReq)
	if delRec.Code != http.StatusOK {
		t.Fatalf("DeleteFamilyGroup status = %d", delRec.Code)
	}
}
