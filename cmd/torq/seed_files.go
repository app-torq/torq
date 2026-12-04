package main

import (
	"embed"
	"time"

	"github.com/app-torq/torq/internal/pdf"
)

// demoPhotos are the vehicle pictures; demo/NOTICE.md lists their authors
// and licenses.
//
//go:embed demo/*.jpg
var demoPhotos embed.FS

// photoCredit is the credit line of one photo, shown on its vehicle's spec
// sheet as the licenses ask for attribution.
type photoCredit struct {
	file, author, license, licenseURL, source string
}

func (c photoCredit) String() string {
	license := c.license
	if c.licenseURL != "" {
		license += " (" + c.licenseURL + ")"
	}
	return c.author + ", " + license + ", via Wikimedia Commons: " + c.source
}

// document is a one-page receipt or reference sheet for the demo attachments.
type document struct {
	title, shop, date string
	lines             [][2]string // description, amount or value
	total, note       string
}

func (d document) pdf() ([]byte, error) {
	doc := pdf.New(pdf.Info{Title: d.title, Created: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)})
	p := doc.AddPage()
	left, right := pdf.MM(20), pdf.PageWidth-pdf.MM(20)
	head := pdf.Style{Size: 20, Bold: true}
	body := pdf.Style{Size: 11}
	gray := pdf.Style{Size: 10, Color: pdf.Gray}
	y := pdf.MM(30)
	p.Text(left, y, head, d.title)
	y += 22
	p.Text(left, y, gray, d.shop)
	if d.date != "" {
		p.Text(right-pdf.Width(d.date, gray), y, gray, d.date)
	}
	y += 14
	p.Line(left, y, right, y, 0.8, pdf.Light)
	y += 22
	for _, l := range d.lines {
		p.Text(left, y, body, l[0])
		p.Text(right-pdf.Width(l[1], body), y, body, l[1])
		y += 18
	}
	if d.total != "" {
		y += 4
		p.Line(left, y, right, y, 0.8, pdf.Light)
		y += 20
		bold := pdf.Style{Size: 12, Bold: true}
		p.Text(left, y, bold, "Total")
		p.Text(right-pdf.Width(d.total, bold), y, bold, d.total)
		y += 18
	}
	if d.note != "" {
		y += 12
		p.Text(left, y, gray, d.note)
	}
	p.Text(left, pdf.PageHeight-pdf.MM(15), gray, "Sample document from the torq demo data")
	return doc.Bytes()
}
