package weekplans

import "time"

// SendWithin sets how long the reader of a file has to take it.
func (s *Service) SendWithin(d time.Duration) { s.sendWithin = d }
