ARG GO_BASE_IMAGE=golang:1.25.6
ARG TARGETOS=linux
ARG TARGETARCH=amd64
FROM ${GO_BASE_IMAGE} AS benzhi-build
ARG TARGETOS
ARG TARGETARCH
ARG GOPROXY=https://goproxy.cn,direct
ENV GOPROXY=${GOPROXY}
ENV GOTOOLCHAIN=local
ENV CGO_ENABLED=0
WORKDIR /app
COPY go.mod go.sum ./
RUN mkdir -p /go/pkg/mod && go mod download
COPY . .
RUN go build ./...
RUN CGO_ENABLED=0 GOOS="$TARGETOS" GOARCH="$TARGETARCH" go build ./...
RUN mkdir -p /out && CGO_ENABLED=0 GOOS="$TARGETOS" GOARCH="$TARGETARCH" go build -trimpath -o /out/benzhi-app ./cmd/server

FROM ${GO_BASE_IMAGE} AS benzhi-runtime
LABEL io.benzhi.delivery-template="backend-v2"
ENV GOTOOLCHAIN=local
ENV CGO_ENABLED=0
WORKDIR /app
COPY --from=benzhi-build /go/pkg/mod /go/pkg/mod
COPY --from=benzhi-build /root/.cache/go-build /root/.cache/go-build
COPY --from=benzhi-build /app /app
COPY --from=benzhi-build /out/benzhi-app /usr/local/bin/benzhi-app
CMD ["/usr/local/bin/benzhi-app"]
