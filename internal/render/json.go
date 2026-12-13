package render

import (
	"encoding/json"
	"io"

	"github.com/mabunemeh/storage-explain/internal/model"
)

// JSON renders r as indented, exact-integer JSON followed by a newline.
func JSON(w io.Writer, r model.Report) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(r)
}
