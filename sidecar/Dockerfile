# Versions are sourced from mise.toml via build-args in CI (see .github/workflows/build.yml)
ARG GO_VERSION

FROM golang:${GO_VERSION}-alpine AS builder
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY *.go ./
RUN CGO_ENABLED=0 GOOS=linux go build -o sheets-sync .

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=builder /app/sheets-sync /sheets-sync
ENTRYPOINT ["/sheets-sync"]
