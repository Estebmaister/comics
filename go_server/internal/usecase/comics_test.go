package usecase

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"comics/domain"
	"comics/internal/identity"
)

type memoryComicRepo struct {
	comics map[int]domain.Comic
	nextID int
}

func newMemoryComicRepo() *memoryComicRepo {
	return &memoryComicRepo{comics: map[int]domain.Comic{}, nextID: 1}
}

func (r *memoryComicRepo) Ping(context.Context) error { return nil }
func (r *memoryComicRepo) Close() error               { return nil }

func (r *memoryComicRepo) List(_ context.Context, query domain.ComicListQuery) (domain.ComicListResult, error) {
	items := []domain.Comic{}
	for _, comic := range r.comics {
		if comic.Deleted {
			continue
		}
		if query.OnlyTracked && !comic.Track {
			continue
		}
		if query.OnlyUnchecked && (!comic.Track || comic.CurrentChap == comic.ViewedChap) {
			continue
		}
		items = append(items, comic)
	}
	total := len(items)
	if query.Limit > 0 && len(items) > query.Limit {
		items = items[:query.Limit]
	}
	return domain.ComicListResult{
		Comics:      items,
		Total:       total,
		TotalPages:  1,
		CurrentPage: 1,
	}, nil
}

func (r *memoryComicRepo) Get(_ context.Context, id int) (domain.Comic, error) {
	comic, ok := r.comics[id]
	if !ok {
		return domain.Comic{}, domain.ErrComicNotFound
	}
	return comic, nil
}

func (r *memoryComicRepo) FindComicsByDiscoveryTitleKeys(
	_ context.Context,
	scope string,
	titleKeys []string,
) ([]domain.Comic, error) {
	want := map[string]struct{}{}
	for _, key := range titleKeys {
		want[key] = struct{}{}
	}
	seen := map[int]struct{}{}
	out := []domain.Comic{}
	for _, comic := range r.comics {
		if comic.Deleted {
			continue
		}
		for _, title := range comic.Titles {
			if identity.DiscoveryScope(title, comic.ComType) != scope {
				continue
			}
			titleKey := identity.DiscoveryTitleKey(title)
			if _, ok := want[titleKey]; !ok {
				continue
			}
			if _, ok := seen[comic.ID]; ok {
				break
			}
			seen[comic.ID] = struct{}{}
			out = append(out, comic)
			break
		}
	}
	return out, nil
}

func (r *memoryComicRepo) FindComicsByDiscoveryKeyToken(
	_ context.Context,
	scope string,
	token string,
	_ int,
) ([]domain.Comic, error) {
	token = strings.ToLower(strings.TrimSpace(token))
	seen := map[int]struct{}{}
	out := []domain.Comic{}
	for _, comic := range r.comics {
		if comic.Deleted {
			continue
		}
		for _, title := range comic.Titles {
			if identity.DiscoveryScope(title, comic.ComType) != scope {
				continue
			}
			titleKey := identity.DiscoveryTitleKey(title)
			if strings.Contains(titleKey, token) {
				if _, ok := seen[comic.ID]; ok {
					break
				}
				seen[comic.ID] = struct{}{}
				out = append(out, comic)
				break
			}
		}
	}
	return out, nil
}

func (r *memoryComicRepo) SyncDiscoveryKeys(context.Context, int, int, []string) error {
	return nil
}

func (r *memoryComicRepo) DeleteDiscoveryKeysForComic(context.Context, int) error {
	return nil
}

func (r *memoryComicRepo) Create(_ context.Context, comic domain.Comic) (domain.Comic, error) {
	comic.ID = r.nextID
	r.nextID++
	r.comics[comic.ID] = comic
	return comic, nil
}

func (r *memoryComicRepo) Update(_ context.Context, comic domain.Comic) (domain.Comic, error) {
	if _, ok := r.comics[comic.ID]; !ok {
		return domain.Comic{}, domain.ErrComicNotFound
	}
	r.comics[comic.ID] = comic
	return comic, nil
}

func (r *memoryComicRepo) Delete(_ context.Context, id int) error {
	if _, ok := r.comics[id]; !ok {
		return domain.ErrComicNotFound
	}
	delete(r.comics, id)
	return nil
}

func (r *memoryComicRepo) SetCoverVisibility(_ context.Context, id int, visible bool) (domain.Comic, error) {
	comic, ok := r.comics[id]
	if !ok {
		return domain.Comic{}, domain.ErrComicNotFound
	}
	comic.CoverVisible = visible
	r.comics[id] = comic
	return comic, nil
}

func (r *memoryComicRepo) WithTx(_ context.Context, fn func(domain.ComicRepository) error) error {
	return fn(r)
}

func TestComicServiceUpdateLastUpdateFollowsCurrentChap(t *testing.T) {
	ctx := context.Background()
	repo := newMemoryComicRepo()
	svc := NewComicService(repo, nil)
	created, err := svc.Create(ctx, domain.Comic{
		Titles:      []string{"Chapter clock"},
		CurrentChap: 10,
		ComType:     3,
	})
	if err != nil {
		t.Fatal(err)
	}
	fixed := time.Unix(1_700_000_000, 0).UTC()
	seed := created
	seed.LastUpdate = fixed
	if _, err := repo.Update(ctx, seed); err != nil {
		t.Fatal(err)
	}

	viewed := 8
	updated, err := svc.Update(ctx, created.ID, domain.ComicPatch{ViewedChap: &viewed})
	if err != nil {
		t.Fatal(err)
	}
	if updated.LastUpdate.Unix() != fixed.Unix() {
		t.Fatalf("viewed_chap update should not bump last_update, got %d", updated.LastUpdate.Unix())
	}

	track := true
	updated, err = svc.Update(ctx, created.ID, domain.ComicPatch{Track: &track})
	if err != nil {
		t.Fatal(err)
	}
	if updated.LastUpdate.Unix() != fixed.Unix() {
		t.Fatalf("track update should not bump last_update, got %d", updated.LastUpdate.Unix())
	}

	nextChap := 11
	updated, err = svc.Update(ctx, created.ID, domain.ComicPatch{CurrentChap: &nextChap})
	if err != nil {
		t.Fatal(err)
	}
	if !updated.LastUpdate.After(fixed) {
		t.Fatalf("current_chap change should bump last_update, had %v now %v", fixed, updated.LastUpdate)
	}
}

func TestComicServiceUpdateRespectsExplicitZeroAndEmptyValues(t *testing.T) {
	ctx := context.Background()
	svc := NewComicService(newMemoryComicRepo(), nil)
	created, err := svc.Create(ctx, domain.Comic{
		Titles:      []string{"Original"},
		CurrentChap: 10,
		ComType:     3,
		Status:      2,
		PublishedIn: []int{1, 2},
		Genres:      []int{4, 5},
		Description: "description",
		Author:      "author",
		Track:       true,
		ViewedChap:  8,
		Rating:      4,
	})
	if err != nil {
		t.Fatal(err)
	}

	zero := 0
	empty := ""
	emptyInts := []int{}
	track := false
	updated, err := svc.Update(ctx, created.ID, domain.ComicPatch{
		CurrentChap: &zero,
		ViewedChap:  &zero,
		ComType:     &zero,
		Status:      &zero,
		Rating:      &zero,
		Author:      &empty,
		Description: &empty,
		PublishedIn: &emptyInts,
		Genres:      &emptyInts,
		Track:       &track,
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.CurrentChap != 0 || updated.ViewedChap != 0 || updated.ComType != 0 ||
		updated.Status != 0 || updated.Rating != 0 || updated.Track {
		t.Fatalf("expected explicit zero/false fields to apply, got %#v", updated)
	}
	if updated.Author != "" || updated.Description != "" || len(updated.PublishedIn) != 0 || len(updated.Genres) != 0 {
		t.Fatalf("expected empty optional fields to clear, got %#v", updated)
	}
}

func TestComicServiceCoverVisibilityPrecedence(t *testing.T) {
	ctx := context.Background()
	svc := NewComicService(newMemoryComicRepo(), nil)
	created, err := svc.Create(ctx, domain.Comic{
		Titles:       []string{"Cover precedence"},
		Cover:        "old.webp",
		CoverVisible: false,
	})
	if err != nil {
		t.Fatal(err)
	}

	nextCover := "new.webp"
	updated, err := svc.Update(ctx, created.ID, domain.ComicPatch{Cover: &nextCover})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Cover != nextCover || !updated.CoverVisible {
		t.Fatalf("expected changed cover to become visible, got %#v", updated)
	}

	anotherCover := "newer.webp"
	visible := false
	updated, err = svc.Update(ctx, created.ID, domain.ComicPatch{
		Cover:               &anotherCover,
		CoverVisible:        &visible,
		CoverVisiblePresent: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Cover != anotherCover || updated.CoverVisible {
		t.Fatalf("expected explicit cover_visible to win, got %#v", updated)
	}
}

func TestComicServiceMergeRules(t *testing.T) {
	ctx := context.Background()
	repo := newMemoryComicRepo()
	svc := NewComicService(repo, nil)
	base, err := svc.Create(ctx, domain.Comic{
		Titles:       []string{"Base"},
		CurrentChap:  10,
		Cover:        "base.webp",
		CoverVisible: false,
		ComType:      3,
	})
	if err != nil {
		t.Fatal(err)
	}
	duplicate, err := svc.Create(ctx, domain.Comic{
		Titles:       []string{"Duplicate"},
		CurrentChap:  12,
		Cover:        "duplicate.webp",
		CoverVisible: true,
		ComType:      3,
		Track:        true,
	})
	if err != nil {
		t.Fatal(err)
	}

	merged, err := svc.Merge(ctx, base.ID, duplicate.ID)
	if err != nil {
		t.Fatal(err)
	}
	if merged.Cover != duplicate.Cover || !merged.CoverVisible || merged.CurrentChap != 12 || !merged.Track {
		t.Fatalf("expected merged values to prefer richer duplicate data, got %#v", merged)
	}
	if _, err := repo.Get(ctx, duplicate.ID); !errors.Is(err, domain.ErrComicNotFound) {
		t.Fatalf("expected duplicate to be deleted, got %v", err)
	}
}

func TestComicServiceUpdateRatingSkipsDiscoveryCheckForOverlappingTitles(t *testing.T) {
	ctx := context.Background()
	repo := newMemoryComicRepo()
	longTitle := "I may be a beginner, but i'm actually a level 99 overpowered player"
	shortTitle := "I may be a beginner, but i'm actually"
	repo.comics[1] = domain.Comic{
		ID:      1,
		Titles:  []string{shortTitle, longTitle},
		ComType: 3,
		Track:   true,
	}
	repo.comics[2] = domain.Comic{
		ID:      2,
		Titles:  []string{longTitle},
		ComType: 3,
		Track:   true,
	}
	repo.nextID = 3

	svc := NewComicService(repo, nil)
	rating := 4
	updated, err := svc.Update(ctx, 1, domain.ComicPatch{Rating: &rating})
	if err != nil {
		t.Fatalf("expected rating-only update to succeed, got %v", err)
	}
	if updated.Rating != 4 {
		t.Fatalf("expected rating 4, got %d", updated.Rating)
	}
}

func TestComicServiceUpdateCanCleanPollutedTitles(t *testing.T) {
	ctx := context.Background()
	repo := newMemoryComicRepo()
	repo.comics[33616] = domain.Comic{
		ID: 33616,
		Titles: []string{
			"Reincarnator",
			"Reincarnator (alla)",
			"Reincarnator (manhwa)",
			"The reincarnator who repaired junk in the lower slums",
			"The demon lord who returned after 3000 years ~ the strongest reincarnator aims for world domination ~",
		},
		ComType: 3,
		Track:   true,
	}
	repo.comics[11694] = domain.Comic{
		ID:      11694,
		Titles:  []string{"Defective reincarnator becomes the ultimate teacher"},
		ComType: 3,
	}
	repo.nextID = 40000

	svc := NewComicService(repo, nil)
	cleaned := []string{"Reincarnator", "Reincarnator (alla)", "Reincarnator (manhwa)"}
	updated, err := svc.Update(ctx, 33616, domain.ComicPatch{Titles: &cleaned})
	if err != nil {
		t.Fatalf("removing titles must not raise a conflict, got %v", err)
	}
	if len(updated.Titles) != 3 {
		t.Fatalf("expected 3 titles, got %#v", updated.Titles)
	}
}

func TestComicServiceUpdateOnlyChecksAddedTitles(t *testing.T) {
	ctx := context.Background()
	repo := newMemoryComicRepo()
	repo.comics[1] = domain.Comic{
		ID:      1,
		Titles:  []string{"Reincarnator", "Reincarnator (manhwa)"},
		ComType: 3,
	}
	repo.comics[2] = domain.Comic{
		ID:      2,
		Titles:  []string{"Defective reincarnator becomes the ultimate teacher"},
		ComType: 3,
	}
	repo.comics[3] = domain.Comic{ID: 3, Titles: []string{"Solo leveling"}, ComType: 3}
	repo.nextID = 4
	svc := NewComicService(repo, nil)

	renamed := []string{"Reincarnator", "Reincarnator (manhwa)", "Reincarnator (alla)"}
	if _, err := svc.Update(ctx, 1, domain.ComicPatch{Titles: &renamed}); err != nil {
		t.Fatalf("adding a qualified variant of its own title must succeed, got %v", err)
	}

	stolen := []string{"Reincarnator", "Solo Leveling"}
	_, err := svc.Update(ctx, 1, domain.ComicPatch{Titles: &stolen})
	if !errors.Is(err, domain.ErrDiscoveryKeyConflict) {
		t.Fatalf("adding another comic's exact title must still conflict, got %v", err)
	}
}

func TestComicServiceCreateRejectsDuplicate(t *testing.T) {
	ctx := context.Background()
	repo := newMemoryComicRepo()
	svc := NewComicService(repo, nil)
	if _, err := svc.Create(ctx, domain.Comic{Titles: []string{"Solo leveling"}, ComType: 3}); err != nil {
		t.Fatal(err)
	}
	_, err := svc.Create(ctx, domain.Comic{Titles: []string{"Solo Leveling"}, ComType: 3})
	if !errors.Is(err, domain.ErrDiscoveryKeyConflict) {
		t.Fatalf("expected discovery key conflict, got %v", err)
	}
}

func TestComicServiceNormalizesPagination(t *testing.T) {
	ctx := context.Background()
	repo := newMemoryComicRepo()
	svc := NewComicService(repo, nil)
	for i := 0; i < 105; i++ {
		if _, err := svc.Create(ctx, domain.Comic{Titles: []string{fmt.Sprintf("title-%d", i)}}); err != nil {
			t.Fatal(err)
		}
	}

	result, err := svc.List(ctx, domain.ComicListQuery{Offset: -20, Limit: 1000})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Comics) != maxComicPageLimit {
		t.Fatalf("expected limit to clamp to %d, got %d", maxComicPageLimit, len(result.Comics))
	}
}
