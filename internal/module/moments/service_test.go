package moments

import (
	"context"
	"errors"
	"testing"
)

type fakeStore struct {
	savedBody      string
	savedKeep      []int64
	savedImages    []Image
	savedImageURLs []string
}

func (f *fakeStore) Public(context.Context) (bool, error)                    { return true, nil }
func (f *fakeStore) SetPublic(context.Context, bool) error                   { return nil }
func (f *fakeStore) List(context.Context, bool, int64, int) ([]Entry, error) { return nil, nil }
func (f *fakeStore) Get(context.Context, bool, int64) (Entry, error)         { return Entry{}, nil }
func (f *fakeStore) GetImage(context.Context, bool, int64) (Image, error)    { return Image{}, nil }
func (f *fakeStore) Delete(context.Context, int64) error                     { return nil }
func (f *fakeStore) Save(_ context.Context, id int64, body string, public bool, keep []int64, images []Image, imageURLs []string) (Entry, error) {
	f.savedBody = body
	f.savedKeep = keep
	f.savedImages = images
	f.savedImageURLs = imageURLs
	refs := make([]ImageRef, 0, len(imageURLs))
	ids := make([]int64, 0, len(imageURLs))
	for i, u := range imageURLs {
		imgID := int64(i + 1)
		ids = append(ids, imgID)
		refs = append(refs, ImageRef{ID: imgID, URL: u})
	}
	return Entry{ID: max(id, 1), Body: body, Public: public, ImageIDs: ids, Images: refs}, nil
}

func TestSaveWithExternalImageURLs(t *testing.T) {
	repo := &fakeStore{}
	svc := NewService(repo)

	entry, err := svc.Save(context.Background(), 0, Draft{
		Public: true,
		ImageURLs: []string{
			" https://drive.google.com/file/d/1AbCdEfGhIjKlMnOpQrStUvWxYz/view?usp=sharing ",
			"https://drive.google.com/open?id=9ZyXwVuTsRqPoNmLkJiHgFeDcBa",
			"https://example.com/photos/sunset.webp",
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []string{
		"https://drive.google.com/thumbnail?id=1AbCdEfGhIjKlMnOpQrStUvWxYz&sz=w1600",
		"https://drive.google.com/thumbnail?id=9ZyXwVuTsRqPoNmLkJiHgFeDcBa&sz=w1600",
		"https://example.com/photos/sunset.webp",
	}
	if len(repo.savedImageURLs) != len(want) {
		t.Fatalf("got %d urls, want %d", len(repo.savedImageURLs), len(want))
	}
	for i := range want {
		if repo.savedImageURLs[i] != want[i] {
			t.Errorf("url[%d] = %q, want %q", i, repo.savedImageURLs[i], want[i])
		}
	}
	if len(entry.Images) != len(want) {
		t.Fatalf("got %d image refs, want %d", len(entry.Images), len(want))
	}
}

func TestSaveRejectsInvalidExternalImageURLsAndOverflow(t *testing.T) {
	svc := NewService(&fakeStore{})

	invalidCases := []string{
		"",
		"javascript:alert(1)",
		"data:image/png;base64,AAAA",
		"ftp://example.com/a.png",
		"https://user:pass@example.com/a.png",
		"https://example.com/has space.png",
	}
	for _, raw := range invalidCases {
		if _, err := svc.Save(context.Background(), 0, Draft{Body: "test", ImageURLs: []string{raw}}); !errors.Is(err, ErrImageURL) {
			t.Errorf("raw=%q: got err=%v, want ErrImageURL", raw, err)
		}
	}

	if _, err := svc.Save(context.Background(), 0, Draft{
		Body: "too many",
		ImageURLs: []string{
			"https://example.com/1.jpg",
			"https://example.com/2.jpg",
			"https://example.com/3.jpg",
			"https://example.com/4.jpg",
			"https://example.com/5.jpg",
		},
	}); !errors.Is(err, ErrInput) {
		t.Fatalf("expected ErrInput for >4 images, got %v", err)
	}
}
