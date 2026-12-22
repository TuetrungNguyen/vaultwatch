# syntax=docker/dockerfile:1
# Multi-stage build: compile in the Go image, run in distroless as non-root.

FROM golang:1.27 AS build
WORKDIR /src
COPY go.mod go.sum* ./
RUN go mod download
COPY . .
ARG VERSION=dev
ARG COMMIT=none
RUN CGO_ENABLED=0 go build -trimpath \
      -ldflags "-s -w -X github.com/TuetrungNguyen/vaultwatch/internal/version.Version=${VERSION} -X github.com/TuetrungNguyen/vaultwatch/internal/version.Commit=${COMMIT}" \
      -o /out/vw-server ./cmd/vw-server

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/vw-server /usr/local/bin/vw-server
USER nonroot:nonroot
EXPOSE 8200
ENTRYPOINT ["/usr/local/bin/vw-server"]
CMD ["-addr", "0.0.0.0:8200"]
