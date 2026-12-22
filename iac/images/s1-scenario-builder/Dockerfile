FROM node:22-alpine AS mermaid-assets
WORKDIR /assets
COPY /modules/copilot/s1-scenario-builder/package.json /modules/copilot/s1-scenario-builder/package-lock.json ./
RUN npm ci --omit=dev --ignore-scripts --no-audit --no-fund

FROM python:3.14-slim
ENV PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1
WORKDIR /application

COPY /modules/copilot/s1-scenario-builder/requirements.txt .
RUN pip install --no-cache-dir -r requirements.txt

COPY /api/build/python-s1-scenario-builder-api/dist/ /tmp/api/
RUN pip install --no-cache-dir --no-deps /tmp/api/*.whl && rm -rf /tmp/api

COPY /modules/copilot/s1-scenario-builder/main.py .
COPY /modules/copilot/s1-scenario-builder/session_store.py .
COPY /modules/copilot/s1-scenario-builder/agent.py /modules/copilot/s1-scenario-builder/chat_api.py /modules/copilot/s1-scenario-builder/beta.html ./
COPY /modules/copilot/s1-scenario-builder/api_documentation.py /modules/copilot/s1-scenario-builder/workflow_checks.py /modules/copilot/s1-scenario-builder/workflow_blocks.py /api/src/workflow-blocks.schema.yaml ./
COPY /modules/copilot/s1-scenario-builder/prompts/ ./prompts/
COPY --from=mermaid-assets /assets/node_modules/@mermaid-js/tiny/dist/mermaid.tiny.js .

EXPOSE 8080
USER 65534:65534

ENTRYPOINT ["python", "main.py"]
