# The API, the worker and the maintenance commands: one binary, three ways to run it.
#
#   docker build -f deploy/api.Dockerfile --build-arg VERSION=$(git describe --always) -t alder-api .
#   docker run --env-file production.env alder-api api
#   docker run --env-file production.env alder-api worker
#   docker run --env-file migration.env  alder-api migrate up
FROM golang:1.27.5-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY api ./api
COPY cmd ./cmd
COPY config ./config
COPY db ./db
COPY internal ./internal
COPY seed ./seed
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/alder ./cmd/alder

# No shell, no package manager, not root.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/alder /alder
# An image is never a developer's machine. Without this a deployment that forgets
# APP_ENV would run with the settings of one.
ENV APP_ENV=production
EXPOSE 8080
ENTRYPOINT ["/alder"]
CMD ["api"]
