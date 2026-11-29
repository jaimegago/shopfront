# One Dockerfile builds every image; pick the binary with --build-arg CMD.
#   docker build --build-arg CMD=api -t shopfront-api .
FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS build
ARG TARGETOS TARGETARCH CMD VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags "-s -w -X github.com/jaimegago/shopfront/internal/telemetry.Version=$VERSION" \
    -o /out/app ./cmd/$CMD

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/app /app
USER nonroot:nonroot
ENTRYPOINT ["/app"]
