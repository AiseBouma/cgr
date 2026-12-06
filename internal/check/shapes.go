package check

import (
	"fmt"
	"strings"

	"cgr/internal/types"
)

// shapeMsg fills in the type in a message of types.Shapes (those with a %s).
func shapeMsg(why string, t *types.Type) string {
	if strings.Contains(why, "%s") {
		return fmt.Sprintf(why, t)
	}
	return why
}
