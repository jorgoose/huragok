package provider

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"mime/multipart"
	"net/textproto"
)

// Image is a PNG or JPEG sent to a vendor's image-to-3D endpoint.
type Image struct {
	Data          []byte
	MIME          string // "image/png" or "image/jpeg"
	Width, Height int
}

// Input is what a vendor turns into a model: Prompt for text-to-3D, or Image (non-nil) for image-to-3D.
// The two never go together.
type Input struct {
	Prompt string
	Image  *Image
}

// LoadImage checks that data is a PNG or JPEG and reads its size.
// WebP is rejected: the standard library can't read its size, and Tripo's upload doesn't accept it.
func LoadImage(data []byte) (Image, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return Image{}, errors.New("image must be a PNG or JPEG file")
	}
	var mime string
	switch format {
	case "png":
		mime = "image/png"
	case "jpeg":
		mime = "image/jpeg"
	default:
		return Image{}, errors.New("image must be a PNG or JPEG file")
	}
	return Image{Data: data, MIME: mime, Width: cfg.Width, Height: cfg.Height}, nil
}

// Ext returns the file extension for the image's format.
func (i Image) Ext() string {
	if i.MIME == "image/jpeg" {
		return ".jpg"
	}
	return ".png"
}

// Base64 returns the image bytes in standard base64.
func (i Image) Base64() string { return base64.StdEncoding.EncodeToString(i.Data) }

// DataURI returns the image as a data: URI.
func (i Image) DataURI() string { return "data:" + i.MIME + ";base64," + i.Base64() }

// checkImage enforces a vendor's image limits; 0 means no limit.
func checkImage(vendor string, img *Image, maxBytes, minSide, maxSide int) error {
	if maxBytes > 0 && len(img.Data) > maxBytes {
		return fmt.Errorf("image is %.1f MB; %s accepts at most %d MB", float64(len(img.Data))/(1<<20), vendor, maxBytes>>20)
	}
	small := minSide > 0 && (img.Width < minSide || img.Height < minSide)
	large := maxSide > 0 && (img.Width > maxSide || img.Height > maxSide)
	switch {
	case (small || large) && minSide > 0 && maxSide > 0:
		return fmt.Errorf("image is %dx%d; %s needs each side between %d and %d pixels", img.Width, img.Height, vendor, minSide, maxSide)
	case small:
		return fmt.Errorf("image is %dx%d; %s needs each side at least %d pixels", img.Width, img.Height, vendor, minSide)
	case large:
		return fmt.Errorf("image is %dx%d; %s needs each side at most %d pixels", img.Width, img.Height, vendor, maxSide)
	}
	return nil
}

// writeImagePart adds img as a file part with its real Content-Type; CreateFormFile would send application/octet-stream.
func writeImagePart(w *multipart.Writer, field string, img Image) error {
	h := make(textproto.MIMEHeader)
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"; filename="input%s"`, field, img.Ext()))
	h.Set("Content-Type", img.MIME)
	part, err := w.CreatePart(h)
	if err != nil {
		return err
	}
	_, err = part.Write(img.Data)
	return err
}
