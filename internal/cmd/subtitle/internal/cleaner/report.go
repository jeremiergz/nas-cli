package cleaner

// Report tells what was done to a subtitle file.
type Report struct {
	// Cues is the number of cues in the original file, and Kept how many of them are left.
	Cues int
	Kept int
	// Merged is the number of cues added to the previous one, as they were shown at the same time.
	Merged int
	// Edited is the number of cues that were kept with a different text.
	Edited int

	// What was found in cues, including those that were removed.
	Descriptions int
	Speakers     int
	Lyrics       int
	Tags         int
}

// Removed returns how many cues had nothing left to show.
func (r Report) Removed() int {
	return r.Cues - r.Merged - r.Kept
}

// Changed reports whether cleaning made a difference.
func (r Report) Changed() bool {
	return r.Kept != r.Cues || r.Edited > 0
}
