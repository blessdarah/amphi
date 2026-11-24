package foundationhttp

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"unisys/internal/foundation/files"
)

type FileInfo struct {
	ID          string `json:"id" format:"uuid"`
	Purpose     string `json:"purpose"`
	FileName    string `json:"fileName"`
	ContentType string `json:"contentType"`
	Size        int64  `json:"size"`
	Status      string `json:"status"`
}

type FileSlotOutput struct {
	Body struct {
		File      FileInfo  `json:"file"`
		UploadURL string    `json:"uploadUrl" doc:"PUT the file here, with the same Content-Type"`
		ExpiresAt time.Time `json:"expiresAt"`
	}
}

type FileOutput struct{ Body FileInfo }

type FileURLOutput struct {
	Body struct {
		URL       string    `json:"url"`
		ExpiresAt time.Time `json:"expiresAt"`
	}
}

type FileIDInput struct {
	FileID string `path:"fileId" format:"uuid"`
}

type RequestUploadInput struct {
	Body struct {
		Purpose     string `json:"purpose" minLength:"1" maxLength:"40" example:"document" enum:"document,evidence"`
		FileName    string `json:"fileName" minLength:"1" maxLength:"200"`
		ContentType string `json:"contentType" enum:"application/pdf,image/jpeg,image/png"`
		Size        int64  `json:"size" minimum:"1" doc:"In bytes; at most 5 MB"`
	}
}

func fileInfo(f files.File) FileInfo {
	return FileInfo{ID: f.ID.String(), Purpose: f.Purpose, FileName: f.FileName, ContentType: f.ContentType, Size: f.Size, Status: string(f.Status)}
}

// RegisterFiles adds private uploads to api.
func RegisterFiles(api huma.API, s *files.Service) {
	errs := []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict, http.StatusUnprocessableEntity, http.StatusBadGateway}
	huma.Register(api, huma.Operation{OperationID: "requestFileUpload", Method: http.MethodPost, Path: "/v1/files", Tags: []string{tagFiles},
		Summary: "Get a signed upload slot", DefaultStatus: http.StatusCreated, Errors: errs,
	}, func(ctx context.Context, in *RequestUploadInput) (*FileSlotOutput, error) {
		slot, err := s.RequestUpload(ctx, in.Body.Purpose, in.Body.FileName, in.Body.ContentType, in.Body.Size)
		if err != nil {
			return nil, err
		}
		out := &FileSlotOutput{}
		out.Body.File, out.Body.UploadURL, out.Body.ExpiresAt = fileInfo(slot.File), slot.URL, slot.ExpiresAt
		return out, nil
	})
	huma.Register(api, huma.Operation{OperationID: "confirmFileUpload", Method: http.MethodPost, Path: "/v1/files/{fileId}/confirm", Tags: []string{tagFiles},
		Summary: "Confirm an upload: checks its real size and type", Errors: errs,
	}, func(ctx context.Context, in *FileIDInput) (*FileOutput, error) {
		id, err := uuid.Parse(in.FileID)
		if err != nil {
			return nil, huma.Error422UnprocessableEntity("fileId")
		}
		f, err := s.Confirm(ctx, id)
		if err != nil {
			return nil, err
		}
		return &FileOutput{Body: fileInfo(f)}, nil
	})
	huma.Register(api, huma.Operation{OperationID: "getMyFileUrl", Method: http.MethodGet, Path: "/v1/files/{fileId}/url", Tags: []string{tagFiles},
		Summary: "A short-lived link to a file you uploaded", Errors: errs,
	}, func(ctx context.Context, in *FileIDInput) (*FileURLOutput, error) {
		id, err := uuid.Parse(in.FileID)
		if err != nil {
			return nil, huma.Error422UnprocessableEntity("fileId")
		}
		url, until, err := s.MyDownload(ctx, id)
		if err != nil {
			return nil, err
		}
		out := &FileURLOutput{}
		out.Body.URL, out.Body.ExpiresAt = url, until
		return out, nil
	})
}
