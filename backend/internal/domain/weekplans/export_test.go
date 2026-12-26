package weekplans

import (
	"context"
	"time"
)

// SendWithin sets how long the reader of a file has to take a piece of it.
func (s *Service) SendWithin(d time.Duration) { s.sendWithin = d }

// SendFile writes a file of n pieces to a reader with the limits of a real one.
func SendFile(ctx context.Context, n int, take func([]byte) error) error {
	within, end := context.WithTimeout(ctx, sendAtMost)
	defer end()
	w := newPieces(within, sendWithin, take)
	_, err := w.Write(make([]byte, n*pieceBytes))
	return w.close(err)
}
