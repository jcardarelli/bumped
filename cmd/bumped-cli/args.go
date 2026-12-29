package main

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// parseIDArg parses a restaurant ID argument; mirrors the API rule that IDs
// must be positive integers.
func parseIDArg(raw string) (int, error) {
	id, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || id <= 0 {
		return 0, errors.New("id must be a positive integer")
	}
	return id, nil
}

// validateStars enforces the same 0-3 range the API uses.
func validateStars(stars int) (int, error) {
	if stars < 0 || stars > 3 {
		return 0, errors.New("stars must be an integer between 0 and 3")
	}
	return stars, nil
}

// requiredValue trims a required field and rejects empty values, matching the
// API's "X is required" errors.
func requiredValue(value, name string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", fmt.Errorf("%s is required", name)
	}
	return value, nil
}
