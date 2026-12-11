FROM golang:1.25-alpine AS build
WORKDIR /src
COPY go.mod ./
RUN go mod download
COPY . .
RUN go vet ./... && go test ./... && \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/thanos-argocd-backend .

FROM gcr.io/distroless/static:nonroot
COPY --from=build /out/thanos-argocd-backend /thanos-argocd-backend
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/thanos-argocd-backend"]
