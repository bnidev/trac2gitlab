package utils

import (
	"fmt"
	"strings"
)

// FirstTen lists at most ten names and says how many more there are.
func FirstTen(names []string) string {
	if len(names) <= 10 {
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(names[:10], ", "), len(names)-10)
}
