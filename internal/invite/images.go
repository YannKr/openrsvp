package invite

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
)

const uploadsPath = "/api/v1/uploads/"

// An uploaded image is named "<event ID>_<time>.<type>" after the event it was
// uploaded for. A duplicated event and the occurrences of a series show the same
// file as the original, so the name alone does not say who still needs it.

// Images returns the uploaded files that go away together with the given
// events: the ones uploaded for them, and the ones on their cards that belonged
// to an event that is gone. A file that the card of another event shows is left
// out.
func (s *Service) Images(ctx context.Context, eventIDs []string) ([]string, error) {
	if s.uploadsDir == "" || len(eventIDs) == 0 {
		return nil, nil
	}
	going := make(map[string]bool, len(eventIDs))
	for _, id := range eventIDs {
		going[id] = true
	}

	entries, err := os.ReadDir(s.uploadsDir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("list uploads: %w", err)
	}
	candidates := map[string]bool{}
	for _, entry := range entries {
		if owner, _, ok := strings.Cut(entry.Name(), "_"); ok && going[owner] && !entry.IsDir() {
			candidates[entry.Name()] = true
		}
	}
	for _, id := range eventIDs {
		card, err := s.store.FindByEventID(ctx, id)
		if err != nil {
			return nil, err
		}
		if card == nil {
			continue
		}
		name := uploadName(extractBackgroundImage(card.CustomData))
		if mine, err := s.mayRemove(ctx, id, name); err != nil {
			return nil, err
		} else if mine {
			candidates[name] = true
		}
	}

	var names []string
	for name := range candidates {
		used, err := s.store.usedByOthers(ctx, name, going)
		if err != nil {
			return nil, err
		}
		if !used {
			names = append(names, name)
		}
	}
	return names, nil
}

// RemoveImages deletes uploaded files. A file that is already gone is no error.
func (s *Service) RemoveImages(names []string) error {
	var errs []error
	for _, name := range names {
		if err := os.Remove(filepath.Join(s.uploadsDir, name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// removeReplacedImage deletes the image a card showed before it was saved, when
// no card shows it any more. An error leaves the file for the cleanup that comes
// with the end of the event.
func (s *Service) removeReplacedImage(ctx context.Context, eventID, oldCustomData, newCustomData string) {
	name := uploadName(extractBackgroundImage(oldCustomData))
	if s.uploadsDir == "" || name == uploadName(extractBackgroundImage(newCustomData)) {
		return
	}
	if mine, err := s.mayRemove(ctx, eventID, name); err != nil || !mine {
		return
	}
	if used, err := s.store.usedByOthers(ctx, name, nil); err != nil || used {
		return
	}
	_ = s.RemoveImages([]string{name})
}

// removeUnsavedImages deletes the images uploaded for an event that never made
// it to a card.
func (s *Service) removeUnsavedImages(ctx context.Context, eventID string) {
	entries, err := os.ReadDir(s.uploadsDir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasPrefix(entry.Name(), eventID+"_") {
			continue
		}
		if used, err := s.store.usedByOthers(ctx, entry.Name(), nil); err == nil && !used {
			_ = s.RemoveImages([]string{entry.Name()})
		}
	}
}

// mayRemove reports whether an event decides about a file its card shows: it is
// its own, or that of an event that no longer exists. A host can put any address
// on a card, so everything else is left alone.
func (s *Service) mayRemove(ctx context.Context, eventID, name string) (bool, error) {
	owner, _, ok := strings.Cut(name, "_")
	if !ok {
		return false, nil
	}
	if owner == eventID {
		return true, nil
	}
	if uuid.Validate(owner) != nil {
		return false, nil
	}
	exists, err := s.store.eventExists(ctx, owner)
	return !exists, err
}

// uploadName returns the file name in the address of an uploaded image, or ""
// for any other address.
func uploadName(url string) string {
	name, ok := strings.CutPrefix(url, uploadsPath)
	if !ok || !filepath.IsLocal(name) || strings.ContainsAny(name, `/\%?#`) {
		return ""
	}
	return name
}
