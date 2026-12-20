package ai

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// Only fixed diagnostic categories leave this boundary. The response may echo
// any part of a request, including the original mail or API credentials.
func responseError(resp *http.Response, operation, model string) error {
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	message := strings.ReplaceAll(string(data), `\"`, `"`)
	err := fmt.Errorf("%s returned %d", operation, resp.StatusCode)
	if IsContextLengthError(errors.New(message)) {
		return fmt.Errorf("%w (context length exceeded)", err)
	}
	if model != "" && strings.Contains(message, `model "`+model+`" not found`) {
		return &missingModelError{error: err, model: model}
	}
	return err
}

type missingModelError struct {
	error
	model string
}
