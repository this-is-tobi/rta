//go:build race || slowhost

package git

import "time"

// The race detector makes a read of a repository many times slower, on a busy runner past
// the two seconds a status has, and a test that is not about the time failed for it. The
// runs without the detector hold the reads to those seconds, and a test that is about them
// sets its own (lowerStatusTime).
func init() { statusTime = time.Minute }
