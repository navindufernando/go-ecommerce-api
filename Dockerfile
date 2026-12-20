# Build stage: has the Go toolchain, thrown away at the end.
FROM golang:1.27 AS build
WORKDIR /src

# download modules first so Docker can cache them between builds
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -o /api ./cmd

# Run stage: just the binary. No shell, and it doesn't run as root.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /api /api
EXPOSE 8080
ENTRYPOINT ["/api"]
