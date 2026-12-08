FROM alpine:3.21
RUN apk add --no-cache ca-certificates
WORKDIR /application

COPY /modules/scenario/bin/s1-sales .

EXPOSE 8080
USER 65534:65534

ENTRYPOINT ["./s1-sales"]
