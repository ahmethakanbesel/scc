# syntax=docker/dockerfile:1
# One Dockerfile for every Go binary: docker build --build-arg BINARY=api -f build/Dockerfile .

FROM golang:1.27.4-trixie AS build
WORKDIR /src
COPY go.mod go.sum ./
COPY vendor/ vendor/
COPY cmd/ cmd/
COPY internal/ internal/
COPY prompts/ prompts/
ARG BINARY
ARG COMMIT=unknown
ARG BUILT_AT=unknown
RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -mod=vendor -trimpath \
      -ldflags "-s -w -X github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/buildinfo.commit=${COMMIT} -X github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/buildinfo.builtAt=${BUILT_AT}" \
      -o /out/app ./cmd/${BINARY}

FROM gcr.io/distroless/static-debian13:nonroot
COPY --from=build /out/app /app
USER nonroot:nonroot
EXPOSE 8080 9090
ENTRYPOINT ["/app"]
