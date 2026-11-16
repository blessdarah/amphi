# Multi-stage build: static binary, distroless base, non-root user.
#   docker build --build-arg BIN=api --build-arg PKG=./cmd/api --build-arg APP_VERSION=v0.1.0 .
FROM golang:1.27 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG BIN=api
ARG PKG=./cmd/api
ARG APP_VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/app ${PKG}

FROM gcr.io/distroless/static-debian12:nonroot
ARG APP_VERSION=dev
ENV APP_VERSION=${APP_VERSION}
COPY --from=build /out/app /app
USER nonroot:nonroot
ENTRYPOINT ["/app"]
