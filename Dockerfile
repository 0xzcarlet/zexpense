FROM golang:1.27-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG SERVICE
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /service ./cmd/${SERVICE}

FROM debian:bookworm-slim
RUN useradd --uid 10001 --create-home app && mkdir -p /data/imports && chown -R app:app /data
COPY --from=build /service /service
USER app
ENTRYPOINT ["/service"]
