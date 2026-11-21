package adapter

import (
	"context"

	"github.com/google/uuid"

	"unisys/internal/foundation/course"
	"unisys/internal/foundation/curriculum"
)

// CourseUsage adapts curriculum.Directory → course.UsageChecker: a course is in use once an
// approved curriculum version lists it (BR-FND-013, BR-FND-015).
func CourseUsage(d *curriculum.Directory) course.UsageChecker { return courseUsage{d} }

type courseUsage struct{ d *curriculum.Directory }

func (u courseUsage) InUse(ctx context.Context, courseID uuid.UUID) (bool, error) {
	return u.d.CourseInApproved(ctx, courseID)
}
