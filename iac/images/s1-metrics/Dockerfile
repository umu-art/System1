FROM python:3.14-slim
ENV PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1
WORKDIR /application

COPY /modules/analytics/s1-metrics/requirements.txt .
RUN pip install --no-cache-dir -r requirements.txt

COPY /api/build/python-s1-metrics-api/dist/ /tmp/api/
RUN pip install --no-cache-dir --no-deps /tmp/api/*.whl && rm -rf /tmp/api

COPY /modules/analytics/s1-metrics/auth.py /modules/analytics/s1-metrics/access.py ./
COPY /modules/analytics/s1-metrics/main.py /modules/analytics/s1-metrics/catalog.py /modules/analytics/s1-metrics/load_guard.py ./
COPY /modules/analytics/s1-metrics/metrics_service.py /modules/analytics/s1-metrics/repository.py ./
COPY /modules/analytics/s1-metrics/*.sql ./

EXPOSE 8080
USER 65534:65534

ENTRYPOINT ["python", "main.py"]
