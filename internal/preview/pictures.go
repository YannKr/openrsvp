package preview

import (
	"container/list"
	"context"
	"errors"
	"fmt"
	"image"
	"sync"
	"time"
)

const (
	maxPictures     = 64
	maxPictureBytes = 16 << 20
	drawWait        = 10 * time.Second
)

var errBusy = errors.New("too many pictures to draw")

// pictures keeps drawn cards in memory. It draws one card at a time, and each
// card once however many visitors ask for it together.
type pictures struct {
	slot chan struct{}

	mu      sync.Mutex
	items   map[string]*list.Element
	recent  *list.List // Of picture, the last used first.
	bytes   int
	pending map[string]*drawing
	drawn   int // How many cards were drawn, for tests.
}

type picture struct {
	version string
	png     []byte
}

type drawing struct {
	done chan struct{}
	png  []byte
	err  error
}

func newPictures() *pictures {
	return &pictures{
		slot:    make(chan struct{}, 1),
		items:   map[string]*list.Element{},
		recent:  list.New(),
		pending: map[string]*drawing{},
	}
}

// get returns the picture for a version, drawing it when needed.
func (p *pictures) get(ctx context.Context, version string, draw func() ([]byte, error)) ([]byte, error) {
	p.mu.Lock()
	if e, ok := p.items[version]; ok {
		p.recent.MoveToFront(e)
		p.mu.Unlock()
		return e.Value.(picture).png, nil
	}
	d, ok := p.pending[version]
	if !ok {
		if len(p.pending) >= maxPictures {
			p.mu.Unlock()
			return nil, errBusy
		}
		d = &drawing{done: make(chan struct{})}
		p.pending[version] = d
		// Not tied to this visitor: others may wait for the same picture.
		go p.draw(version, d, draw)
	}
	p.mu.Unlock()

	select {
	case <-d.done:
		return d.png, d.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (p *pictures) draw(version string, d *drawing, draw func() ([]byte, error)) {
	defer func() {
		// Without this, a decoder panic on a strange upload stops the server.
		if r := recover(); r != nil {
			d.png, d.err = nil, fmt.Errorf("draw picture: panic: %v", r)
		}
		p.mu.Lock()
		delete(p.pending, version)
		if d.err == nil {
			p.keep(picture{version, d.png})
		}
		p.mu.Unlock()
		close(d.done)
	}()

	timeout := time.NewTimer(drawWait)
	defer timeout.Stop()
	select {
	case p.slot <- struct{}{}:
		defer func() { <-p.slot }()
	case <-timeout.C:
		d.err = errBusy
		return
	}
	p.mu.Lock()
	p.drawn++
	p.mu.Unlock()
	d.png, d.err = draw()
}

// keep stores a picture and drops the longest unused ones. The caller holds mu.
func (p *pictures) keep(pic picture) {
	p.items[pic.version] = p.recent.PushFront(pic)
	p.bytes += len(pic.png)
	for p.recent.Len() > 1 && (p.recent.Len() > maxPictures || p.bytes > maxPictureBytes) {
		old := p.recent.Remove(p.recent.Back()).(picture)
		delete(p.items, old.version)
		p.bytes -= len(old.png)
	}
}

// drawCard renders a card with its uploaded background, or without it when
// the upload cannot be used.
func (h *Handler) drawCard(card Card, upload string) ([]byte, error) {
	var backdrop image.Image
	if upload != "" {
		img, err := loadUpload(h.uploadsDir, upload)
		if err != nil {
			h.logger.Warn().Err(err).Msg("link preview: background image not used")
		} else {
			backdrop = img
		}
	}
	return render(card, backdrop)
}
