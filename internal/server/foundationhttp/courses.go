// Package foundationhttp is the HTTP API for the foundation context (calendar, course bank).
// The structs here are the wire shapes: huma validates requests against them and
// generates the OpenAPI document from them. No business rules live here.
package foundationhttp

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"unisys/internal/foundation/course"
	"unisys/internal/platform/i18n"
)

// ---------- wire types ----------

type Hours struct {
	Lecture   int `json:"lecture" minimum:"0" maximum:"500" doc:"Lecture hours per semester"`
	Tutorial  int `json:"tutorial" minimum:"0" maximum:"500"`
	Practical int `json:"practical" minimum:"0" maximum:"500"`
}

type Weighting struct {
	CA   int `json:"ca" minimum:"0" maximum:"100" example:"30" doc:"Continuous assessment, percent"`
	Exam int `json:"exam" minimum:"0" maximum:"100" example:"70" doc:"Exam, percent. ca + exam must be 100"`
}

type Course struct {
	ID               string     `json:"id" format:"uuid"`
	DepartmentID     string     `json:"departmentId" format:"uuid"`
	Code             string     `json:"code" example:"CSC301"`
	Title            string     `json:"title" doc:"In the caller's language"`
	TitleEN          string     `json:"titleEn"`
	TitleFR          string     `json:"titleFr"`
	Credits          int        `json:"credits"`
	Hours            Hours      `json:"hours"`
	Weighting        Weighting  `json:"weighting"`
	Language         string     `json:"language" enum:"en,fr,bilingual"`
	Description      string     `json:"description"`
	LearningOutcomes []string   `json:"learningOutcomes"`
	Status           string     `json:"status" enum:"active,retired"`
	Version          int        `json:"version" doc:"Send this back when you edit, retire or delete the course"`
	CreatedAt        time.Time  `json:"createdAt"`
	UpdatedAt        time.Time  `json:"updatedAt"`
	RetiredAt        *time.Time `json:"retiredAt,omitempty"`
}

type CourseOutput struct{ Body Course }

// ---- create ----

type CreateCourseInput struct {
	Body struct {
		DepartmentID     string    `json:"departmentId" format:"uuid" doc:"Owning department"`
		Code             string    `json:"code" minLength:"5" maxLength:"10" example:"CSC301" doc:"Normalised to upper case without spaces; never reused"`
		TitleEN          string    `json:"titleEn" minLength:"1" maxLength:"200" example:"Data Structures"`
		TitleFR          string    `json:"titleFr" minLength:"1" maxLength:"200" example:"Structures de données"`
		Credits          int       `json:"credits" minimum:"1" maximum:"30" example:"6"`
		Hours            Hours     `json:"hours"`
		Weighting        Weighting `json:"weighting"`
		Language         string    `json:"language,omitempty" enum:"en,fr,bilingual" default:"en"`
		Description      string    `json:"description,omitempty" maxLength:"4000"`
		LearningOutcomes []string  `json:"learningOutcomes,omitempty" maxItems:"20"`
	}
}

type CreateCourseOutput struct {
	Location string `header:"Location"`
	Body     Course
}

// ---- list ----

type ListCoursesInput struct {
	DepartmentID string `query:"departmentId" format:"uuid" doc:"Only this department's courses"`
	Status       string `query:"status" enum:"active,retired" doc:"Default: both"`
	Credits      int    `query:"credits" minimum:"0" maximum:"30" doc:"Only courses with exactly this many credits (0 = any)"`
	Q            string `query:"q" maxLength:"100" doc:"Code prefix, or part of the English or French title"`
	Limit        int    `query:"limit" minimum:"1" maximum:"100" default:"20"`
	After        string `query:"after" maxLength:"10" doc:"nextAfter from the previous page"`
}

type CoursePage struct {
	Items     []Course `json:"items"`
	NextAfter string   `json:"nextAfter,omitempty" doc:"Pass as ?after= for the next page; absent on the last page"`
}

type ListCoursesOutput struct{ Body CoursePage }

// ---- get / update / retire / delete ----

type CourseIDInput struct {
	CourseID string `path:"courseId" format:"uuid"`
}

type UpdateCourseInput struct {
	CourseID string `path:"courseId" format:"uuid"`
	Body     struct {
		Version          int        `json:"version" minimum:"1" doc:"The version you last read"`
		TitleEN          *string    `json:"titleEn,omitempty" minLength:"1" maxLength:"200"`
		TitleFR          *string    `json:"titleFr,omitempty" minLength:"1" maxLength:"200"`
		Credits          *int       `json:"credits,omitempty" minimum:"1" maximum:"30" doc:"Refused once a curriculum uses the course (BR-FND-013)"`
		Hours            *Hours     `json:"hours,omitempty"`
		Weighting        *Weighting `json:"weighting,omitempty" doc:"Refused once a curriculum uses the course (BR-FND-013)"`
		Language         *string    `json:"language,omitempty" enum:"en,fr,bilingual"`
		Description      *string    `json:"description,omitempty" maxLength:"4000"`
		LearningOutcomes *[]string  `json:"learningOutcomes,omitempty" maxItems:"20"`
	}
}

type RetireCourseInput struct {
	CourseID string `path:"courseId" format:"uuid"`
	Body     struct {
		Version int    `json:"version" minimum:"1" doc:"The version you last read"`
		Reason  string `json:"reason,omitempty" maxLength:"500" doc:"Kept in the audit log"`
	}
}

type DeleteCourseInput struct {
	CourseID string `path:"courseId" format:"uuid"`
	Version  int    `query:"version" required:"true" minimum:"1" doc:"The version you last read"`
}

// ---------- operations ----------

var manageErrors = []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict}

// Register adds the course bank operations to api.
func Register(api huma.API, courses *course.Service) {
	huma.Register(api, huma.Operation{
		OperationID: "createCourse", Method: http.MethodPost, Path: "/v1/courses", Tags: []string{tagCourses},
		Summary:       "Create a course (HOD of the department, or registrar)",
		Description:   "The course starts active. `course.code_taken` (409) also covers codes of deleted courses: codes are never reused.",
		DefaultStatus: http.StatusCreated,
		Errors:        []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusConflict},
	}, func(ctx context.Context, in *CreateCourseInput) (*CreateCourseOutput, error) {
		b := in.Body
		c, err := courses.Create(ctx, uuid.MustParse(b.DepartmentID), b.Code, course.Details{
			TitleEN: b.TitleEN, TitleFR: b.TitleFR, Credits: b.Credits,
			Hours:     course.Hours(b.Hours),
			Weighting: course.Weighting(b.Weighting),
			Language:  course.Language(b.Language), Description: b.Description, LearningOutcomes: b.LearningOutcomes,
		})
		if err != nil {
			return nil, err
		}
		return &CreateCourseOutput{Location: "/v1/courses/" + c.ID.String(), Body: toCourse(ctx, c)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "listCourses", Method: http.MethodGet, Path: "/v1/courses", Tags: []string{tagCourses},
		Summary: "Search the course bank (anyone signed in)",
		Errors:  []int{http.StatusUnauthorized},
	}, func(ctx context.Context, in *ListCoursesInput) (*ListCoursesOutput, error) {
		f := course.Filter{Query: in.Q}
		if in.DepartmentID != "" {
			d := uuid.MustParse(in.DepartmentID)
			f.DepartmentID = &d
		}
		if in.Status != "" {
			s := course.Status(in.Status)
			f.Status = &s
		}
		if in.Credits > 0 {
			f.Credits = &in.Credits
		}
		if in.After != "" {
			f.After = &in.After
		}
		p, err := courses.List(ctx, f, in.Limit)
		if err != nil {
			return nil, err
		}
		out := CoursePage{Items: make([]Course, 0, len(p.Items))}
		for _, c := range p.Items {
			out.Items = append(out.Items, toCourse(ctx, c))
		}
		if p.NextAfter != nil {
			out.NextAfter = *p.NextAfter
		}
		return &ListCoursesOutput{Body: out}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getCourse", Method: http.MethodGet, Path: "/v1/courses/{courseId}", Tags: []string{tagCourses},
		Summary: "Get one course (anyone signed in)",
		Errors:  []int{http.StatusUnauthorized, http.StatusNotFound},
	}, func(ctx context.Context, in *CourseIDInput) (*CourseOutput, error) {
		c, err := courses.Get(ctx, uuid.MustParse(in.CourseID))
		if err != nil {
			return nil, err
		}
		return &CourseOutput{Body: toCourse(ctx, c)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "updateCourse", Method: http.MethodPatch, Path: "/v1/courses/{courseId}", Tags: []string{tagCourses},
		Summary:     "Edit an active course; send only the fields that change",
		Description: "`conflict.stale_version` (409) means someone changed the course since you read it: reload and retry.",
		Errors:      manageErrors,
	}, func(ctx context.Context, in *UpdateCourseInput) (*CourseOutput, error) {
		b := in.Body
		ch := course.Changes{TitleEN: b.TitleEN, TitleFR: b.TitleFR, Credits: b.Credits,
			Description: b.Description, LearningOutcomes: b.LearningOutcomes}
		if b.Hours != nil {
			h := course.Hours(*b.Hours)
			ch.Hours = &h
		}
		if b.Weighting != nil {
			w := course.Weighting(*b.Weighting)
			ch.Weighting = &w
		}
		if b.Language != nil {
			l := course.Language(*b.Language)
			ch.Language = &l
		}
		c, err := courses.Update(ctx, uuid.MustParse(in.CourseID), b.Version, ch)
		if err != nil {
			return nil, err
		}
		return &CourseOutput{Body: toCourse(ctx, c)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "retireCourse", Method: http.MethodPost, Path: "/v1/courses/{courseId}/retire", Tags: []string{tagCourses},
		Summary: "Retire a course that is no longer taught; it stays on old transcripts",
		Errors:  manageErrors,
	}, func(ctx context.Context, in *RetireCourseInput) (*CourseOutput, error) {
		c, err := courses.Retire(ctx, uuid.MustParse(in.CourseID), in.Body.Version, in.Body.Reason)
		if err != nil {
			return nil, err
		}
		return &CourseOutput{Body: toCourse(ctx, c)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "deleteCourse", Method: http.MethodDelete, Path: "/v1/courses/{courseId}", Tags: []string{tagCourses},
		Summary:       "Delete an active course that no curriculum uses",
		Description:   "`course.in_use` (409) means a curriculum uses it: retire it instead. The code stays reserved.",
		DefaultStatus: http.StatusNoContent,
		Errors:        manageErrors,
	}, func(ctx context.Context, in *DeleteCourseInput) (*struct{}, error) {
		return nil, courses.Delete(ctx, uuid.MustParse(in.CourseID), in.Version)
	})
}

// ---------- mapping ----------

func toCourse(ctx context.Context, c course.Course) Course {
	outcomes := c.LearningOutcomes
	if outcomes == nil {
		outcomes = []string{}
	}
	return Course{
		ID:               c.ID.String(),
		DepartmentID:     c.DepartmentID.String(),
		Code:             c.Code,
		Title:            c.Title(i18n.LocaleFrom(ctx)),
		TitleEN:          c.TitleEN,
		TitleFR:          c.TitleFR,
		Credits:          c.Credits,
		Hours:            Hours(c.Hours),
		Weighting:        Weighting(c.Weighting),
		Language:         string(c.Language),
		Description:      c.Description,
		LearningOutcomes: outcomes,
		Status:           string(c.Status),
		Version:          c.Version,
		CreatedAt:        c.CreatedAt.UTC(),
		UpdatedAt:        c.UpdatedAt.UTC(),
		RetiredAt:        utc(c.RetiredAt),
	}
}

func utc(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}
