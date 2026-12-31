package aligner

import (
	"bufio"
	"bytes"
	"compress/gzip"
	_ "embed"
	"fmt"
	"strings"
	"sync"
)

//go:generate go run ./internal/generate

// See dictionary.md for its source and license.
//
//go:embed dictionary.tsv.gz
var dictionaryData []byte

// dictionary maps the normalized words of a language to the stems of their translations.
type dictionary struct {
	byWord map[string][]string
	// For inflected words, which have no entry of their own.
	byStem map[string][]string
}

func (d *dictionary) add(word, translation string) {
	if translation = stem(translation); translation == "" {
		return
	}
	d.byWord[word] = append(d.byWord[word], translation)
	if key := stem(word); key != "" {
		d.byStem[key] = append(d.byStem[key], translation)
	}
}

func (d *dictionary) translate(word string) []string {
	if translations, ok := d.byWord[word]; ok {
		return translations
	}
	return d.byStem[stem(word)]
}

// dictionaries returns the translations from each language.
var dictionaries = sync.OnceValues(func() (map[string]*dictionary, error) {
	reader, err := gzip.NewReader(bytes.NewReader(dictionaryData))
	if err != nil {
		return nil, fmt.Errorf("failed to read dictionary: %w", err)
	}

	newDictionary := func() *dictionary {
		return &dictionary{byWord: map[string][]string{}, byStem: map[string][]string{}}
	}
	fromEnglish, fromFrench := newDictionary(), newDictionary()

	scanner := bufio.NewScanner(reader)
	for scanner.Scan() {
		english, translations, _ := strings.Cut(normalize(scanner.Text()), "\t")
		for french := range strings.FieldsSeq(translations) {
			fromEnglish.add(english, french)
			fromFrench.add(french, english)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("failed to read dictionary: %w", err)
	}

	return map[string]*dictionary{English: fromEnglish, French: fromFrench}, nil
})
