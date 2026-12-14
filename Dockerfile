FROM golang:1.23-alpine AS build
WORKDIR /src
COPY backend/go.mod ./
RUN go mod download
COPY backend/ ./
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/netcore-api ./cmd/netcore-api

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/netcore-api /netcore-api
EXPOSE 8080
ENTRYPOINT ["/netcore-api"]
