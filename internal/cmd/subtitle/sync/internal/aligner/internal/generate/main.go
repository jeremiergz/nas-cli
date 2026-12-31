// Command generate rebuilds the dictionary of the aligner package from the latest WikDict data.
package main

import (
	"compress/gzip"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"os/signal"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/sync/errgroup"
)

const (
	sourceURL  = "https://download.wikdict.com/dictionaries/tei/recommended/"
	outputPath = "dictionary.tsv.gz"
)

// Excludes expressions, and words that are too short to help.
var wordRegexp = regexp.MustCompile(`^\p{L}{3,}$`)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	if err := run(ctx); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	var fromEnglish, fromFrench []pair
	eg, ctx := errgroup.WithContext(ctx)
	eg.Go(func() (err error) {
		fromEnglish, err = download(ctx, "eng-fra.tei")
		return err
	})
	eg.Go(func() (err error) {
		fromFrench, err = download(ctx, "fra-eng.tei")
		return err
	})
	if err := eg.Wait(); err != nil {
		return err
	}

	dictionary := map[string][]string{}
	for _, p := range fromEnglish {
		dictionary[p.word] = append(dictionary[p.word], p.translation)
	}
	for _, p := range fromFrench {
		dictionary[p.translation] = append(dictionary[p.translation], p.word)
	}

	file, err := os.Create(outputPath)
	if err != nil {
		return fmt.Errorf("failed to create dictionary: %w", err)
	}
	if err := errors.Join(write(file, dictionary), file.Close()); err != nil {
		return fmt.Errorf("failed to write dictionary: %w", err)
	}
	fmt.Printf("%d English words written to %s\n", len(dictionary), outputPath)
	return nil
}

func write(w io.Writer, dictionary map[string][]string) error {
	compressed, err := gzip.NewWriterLevel(w, gzip.BestCompression)
	if err != nil {
		return err
	}
	for _, english := range slices.Sorted(maps.Keys(dictionary)) {
		french := slices.Compact(slices.Sorted(slices.Values(dictionary[english])))
		if _, err := fmt.Fprintf(compressed, "%s\t%s\n", english, strings.Join(french, " ")); err != nil {
			return err
		}
	}
	return compressed.Close()
}

type pair struct {
	word        string
	translation string
}

func download(ctx context.Context, name string) ([]pair, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, sourceURL+name, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to download %s: %w", name, err)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return nil, fmt.Errorf("failed to download %s: %w", name, err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("failed to download %s: unexpected status %s", name, response.Status)
	}

	pairs, err := parse(response.Body)
	if err == nil && len(pairs) == 0 {
		err = errors.New("no translation found")
	}
	if err != nil {
		return nil, fmt.Errorf("failed to read %s: %w", name, err)
	}
	return pairs, nil
}

// entry is a word in a TEI dictionary.
type entry struct {
	Words  []string `xml:"form>orth"`
	Senses []sense  `xml:"sense"`
}

type sense struct {
	Citations []struct {
		Type   string   `xml:"type,attr"`
		Quotes []string `xml:"quote"`
	} `xml:"cit"`
	Senses []sense `xml:"sense"`
}

func (s sense) translations() []string {
	var translations []string
	for _, citation := range s.Citations {
		// Others are examples.
		if citation.Type == "trans" {
			translations = append(translations, citation.Quotes...)
		}
	}
	for _, sense := range s.Senses {
		translations = append(translations, sense.translations()...)
	}
	return translations
}

func parse(r io.Reader) ([]pair, error) {
	var pairs []pair
	decoder := xml.NewDecoder(r)
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			return pairs, nil
		}
		if err != nil {
			return nil, err
		}
		start, ok := token.(xml.StartElement)
		if !ok || start.Name.Local != "entry" {
			continue
		}

		var e entry
		if err := decoder.DecodeElement(&e, &start); err != nil {
			return nil, err
		}
		for _, sense := range e.Senses {
			for _, translation := range sense.translations() {
				for _, word := range e.Words {
					p := pair{word: normalize(word), translation: normalize(translation)}
					if wordRegexp.MatchString(p.word) && wordRegexp.MatchString(p.translation) {
						pairs = append(pairs, p)
					}
				}
			}
		}
	}
}

func normalize(word string) string {
	return strings.ToLower(strings.TrimSpace(word))
}
