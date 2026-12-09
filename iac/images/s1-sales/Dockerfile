FROM alpine:3.21
RUN apk add --no-cache ca-certificates
WORKDIR /application

COPY /modules/scenario/bin/s1-sales .

EXPOSE 8080
USER 65534:65534

ENTRYPOINT [ \
  "/bin/sh", "-c", \
  "if [ -z \"${GOMEMLIMIT:-}\" ] && [ -n \"${K8S_MEM_LIMIT:-}\" ]; then export GOMEMLIMIT=$((K8S_MEM_LIMIT / 100 * 80)); fi; exec ./s1-sales \"$@\"", \
  "--" \
]
