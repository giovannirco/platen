package config

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/giovannirco/platen/internal/imageadjust"
	"github.com/giovannirco/platen/internal/mailer"
)

// Preset is a named scan with its settings and where the document goes, run
// with one tap, one API call or one MCP argument.
type Preset struct {
	ID   string `yaml:"id" json:"id"`
	Name string `yaml:"name" json:"name"`
	// Scanner is the scanner id; empty means the default scanner.
	Scanner    string                `yaml:"scanner" json:"scanner,omitempty"`
	Source     string                `yaml:"source" json:"source,omitempty"`
	Duplex     bool                  `yaml:"duplex" json:"duplex,omitempty"`
	Resolution int                   `yaml:"resolution" json:"resolution,omitempty"`
	Color      string                `yaml:"color" json:"color,omitempty"`
	Paper      string                `yaml:"paper" json:"paper,omitempty"`
	SkipBlank  bool                  `yaml:"skip_blank" json:"skip_blank,omitempty"`
	Adjust     *imageadjust.Settings `yaml:"adjust" json:"adjust,omitempty"`
	// Destination is where the finished document is sent. With neither
	// Paperless nor Email the scan is only kept, to be filed from the UI.
	Destination PresetDestination `yaml:"destination" json:"-"`
}

// PresetDestination holds at most one of Paperless and Email.
type PresetDestination struct {
	Paperless *PresetPaperless `yaml:"paperless"`
	Email     *PresetEmail     `yaml:"email"`
}

// Kind is "paperless", "email" or "none".
func (d PresetDestination) Kind() string {
	switch {
	case d.Paperless != nil:
		return "paperless"
	case d.Email != nil:
		return "email"
	}
	return "none"
}

// PresetPaperless files the document in Paperless-ngx. The correspondent and
// the document type must exist there when the preset runs; tags that don't
// exist yet are created, as when filing by hand.
type PresetPaperless struct {
	Title         string   `yaml:"title"`
	Tags          []string `yaml:"tags"`
	Correspondent string   `yaml:"correspondent"`
	DocumentType  string   `yaml:"document_type"`
}

// PresetEmail sends the PDF to one address from email.allowed_recipients.
type PresetEmail struct {
	To      string `yaml:"to"`
	Subject string `yaml:"subject"`
}

const (
	maxPresetName  = 128
	maxPresetTags  = 20
	maxSubjectLen  = 200
	maxPresetTitle = 128
)

var presetPapers = map[string]bool{
	"a4": true, "a5": true, "a6": true, "b5": true, "letter": true, "legal": true, "4x6": true, "5x7": true, "full": true,
}

// Preset returns the preset with the given id, or nil.
func (c *Config) Preset(id string) *Preset {
	for i := range c.Presets {
		if c.Presets[i].ID == id {
			return &c.Presets[i]
		}
	}
	return nil
}

func (c *Config) validatePresets() []error {
	var errs []error
	if len(c.Presets) > 0 && len(c.Scanners) == 0 {
		errs = append(errs, errors.New("presets: no scanner is configured"))
	}
	seen := map[string]bool{}
	for i := range c.Presets {
		p := &c.Presets[i]
		field := fmt.Sprintf("presets[%d]", i)
		if !idPattern.MatchString(p.ID) {
			errs = append(errs, fmt.Errorf("%s.id %q: use lower-case letters, digits, '-' or '_'", field, p.ID))
		}
		if seen[p.ID] {
			errs = append(errs, fmt.Errorf("presets: duplicate id %q", p.ID))
		}
		seen[p.ID] = true
		if p.Name == "" {
			p.Name = p.ID
		}
		errs = append(errs, textErrs(field+".name", p.Name, maxPresetName)...)
		errs = append(errs, c.validatePresetScan(field, p)...)
		errs = append(errs, c.validatePresetDestination(field+".destination", p.Destination)...)
	}
	return errs
}

func (c *Config) validatePresetScan(field string, p *Preset) []error {
	var errs []error
	if p.Scanner != "" && !c.hasScanner(p.Scanner) {
		errs = append(errs, fmt.Errorf("%s.scanner %q is not a configured scanner", field, p.Scanner))
	}
	switch p.Source {
	case "", "flatbed", "feeder":
	default:
		errs = append(errs, fmt.Errorf("%s.source %q: use flatbed or feeder", field, p.Source))
	}
	if p.Duplex && p.Source != "feeder" {
		errs = append(errs, fmt.Errorf("%s.duplex: only the feeder scans both sides; set source: feeder", field))
	}
	switch p.Color {
	case "", "color", "gray":
	default:
		errs = append(errs, fmt.Errorf("%s.color %q: use color or gray", field, p.Color))
	}
	if p.Resolution != 0 && (p.Resolution < 50 || p.Resolution > 4800) {
		errs = append(errs, fmt.Errorf("%s.resolution %d: use a resolution the scanner offers, such as 150, 300 or 600", field, p.Resolution))
	}
	if p.Paper != "" && !validPaper(p.Paper) {
		errs = append(errs, fmt.Errorf("%s.paper %q: use a4, letter, legal, a5, full or a size in millimetres such as 100x150", field, p.Paper))
	}
	if p.Adjust != nil {
		if err := p.Adjust.Validate(); err != nil {
			errs = append(errs, fmt.Errorf("%s.adjust: %v", field, err))
		}
	}
	return errs
}

func (c *Config) validatePresetDestination(field string, d PresetDestination) []error {
	var errs []error
	if d.Paperless != nil && d.Email != nil {
		return append(errs, fmt.Errorf("%s: set paperless or email, not both", field))
	}
	if pl := d.Paperless; pl != nil {
		if !c.Paperless.Enabled() {
			errs = append(errs, fmt.Errorf("%s.paperless: paperless is not configured", field))
		}
		errs = append(errs, textErrs(field+".paperless.title", pl.Title, maxPresetTitle)...)
		errs = append(errs, textErrs(field+".paperless.correspondent", pl.Correspondent, maxPresetName)...)
		errs = append(errs, textErrs(field+".paperless.document_type", pl.DocumentType, maxPresetName)...)
		if len(pl.Tags) > maxPresetTags {
			errs = append(errs, fmt.Errorf("%s.paperless.tags: at most %d tags", field, maxPresetTags))
		}
		for i, tag := range pl.Tags {
			tf := fmt.Sprintf("%s.paperless.tags[%d]", field, i)
			if strings.TrimSpace(tag) == "" {
				errs = append(errs, fmt.Errorf("%s is empty", tf))
			}
			errs = append(errs, textErrs(tf, tag, maxPresetName)...)
		}
	}
	if e := d.Email; e != nil {
		if !c.Email.Enabled() {
			return append(errs, fmt.Errorf("%s.email: email is not configured; set email.allowed_recipients", field))
		}
		if _, err := mailer.Recipient(strings.TrimSpace(e.To), c.Email.AllowedRecipients); err != nil {
			errs = append(errs, fmt.Errorf("%s.email.to %q: %v", field, e.To, err))
		}
		errs = append(errs, textErrs(field+".email.subject", e.Subject, maxSubjectLen)...)
	}
	return errs
}

// textErrs refuses line breaks and more than limit characters in one line of text.
func textErrs(field, s string, limit int) []error {
	var errs []error
	if strings.ContainsAny(s, "\r\n") {
		errs = append(errs, fmt.Errorf("%s contains a line break", field))
	}
	if utf8.RuneCountInString(s) > limit {
		errs = append(errs, fmt.Errorf("%s is longer than %d characters", field, limit))
	}
	return errs
}

func validPaper(paper string) bool {
	paper = strings.ToLower(paper)
	if presetPapers[paper] {
		return true
	}
	var a, b float64
	n, _ := fmt.Sscanf(paper, "%fx%f", &a, &b)
	return n == 2 && a > 0 && b > 0
}

func (c *Config) hasScanner(id string) bool {
	for _, s := range c.Scanners {
		if s.ID == id {
			return true
		}
	}
	return false
}
