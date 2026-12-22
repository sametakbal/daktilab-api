FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /daktilab-api ./cmd/daktilab-api

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /daktilab-api /daktilab-api
EXPOSE 8080
ENTRYPOINT ["/daktilab-api"]
