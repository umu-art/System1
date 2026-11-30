import json
import os
from uuid import UUID, uuid5

import httpx
from fastapi import HTTPException
from pydantic import Field, JsonValue
from starlette.concurrency import run_in_threadpool

from s1_scenario_builder_api.apis.scenario_builder_publication_api import router
from s1_scenario_builder_api.apis.scenario_builder_publication_api_base import BaseScenarioBuilderPublicationApi
from s1_scenario_builder_api.models.publish_workflow_request import PublishWorkflowRequest
from s1_scenario_builder_api.models.published_workflow_dto import PublishedWorkflowDto

from agent import PROMPTS_DIR, Record, Text, TimewebModerationError, output_text
from beta import Session, owned_session


GRAPH_INSTRUCTIONS = (PROMPTS_DIR / "workflow_graph.md").read_text(encoding="utf-8")


class Block(Record):
    id: Text
    type: Text
    metadata: dict[str, JsonValue]


class Graph(Record):
    entryBlockId: Text
    blocks: list[Block] = Field(min_length=1)

    def trigger(self) -> str:
        entry = next((block for block in self.blocks if block.id == self.entryBlockId), None)
        if entry and entry.metadata.get("scope") == "entry":
            if entry.type == "wait_message":
                return "message"
            command = entry.metadata.get("command")
            if entry.type == "command" and isinstance(command, str) and command:
                return f"command:{command}"
        raise HTTPException(422, "Модель не указала допустимый внешний вход.")


def generate_graph(session: Session, index: int, manifest: dict) -> Graph:
    specification = session.agent.specification
    workflow = specification.workflows[index]
    prd = specification.prd.model_dump()
    prd["requirements"] = [
        item for item in prd["requirements"] if item["id"] in workflow.requirement_ids
    ]
    content = {"prd": prd, "workflow": workflow.model_dump(), "manifest": manifest}
    try:
        output = session.agent.respond(
            [{"role": "user", "content": json.dumps(content, ensure_ascii=False)}],
            GRAPH_INSTRUCTIONS,
            text={"format": {"type": "json_object"}},
        )
        result = json.loads(output_text(output))
        if isinstance(result, dict) and isinstance(reason := result.get("unsupportedReason"), str) and reason.strip():
            raise HTTPException(422, reason)
        graph = Graph.model_validate(result)
    except TimewebModerationError as error:
        raise HTTPException(422, "Провайдер отклонил запрос генерации графа.") from error
    except (RuntimeError, ValueError, KeyError, TypeError) as error:
        raise HTTPException(502, "Не удалось получить граф от модели.") from error
    return graph


def validator_client(owner: UUID):
    return httpx.Client(
        base_url=os.getenv("WORKFLOW_VALIDATOR_URL", "http://127.0.0.1:8081"),
        params={"userId": str(owner)}, timeout=10,
    )


def publish(session: Session, index: int, request: PublishWorkflowRequest) -> PublishedWorkflowDto:
    if not session.lock.acquire(blocking=False):
        raise HTTPException(409, "Сессия обрабатывает другой запрос.")
    try:
        if request.revision != session.agent.revision or not session.agent.ready:
            raise HTTPException(409, "Нужна текущая проверенная редакция спецификации.")
        if index >= len(session.agent.specification.workflows):
            raise HTTPException(404, "Карточка сценария не найдена.")
        service_id = request.service_id
        with validator_client(session.owner_id) as client:
            graph = session.graphs.get(index)
            if graph is None:
                response = client.get("/v1/workflow/manifest")
                response.raise_for_status()
                manifest = response.json()
                if not isinstance(manifest, dict) or not isinstance(manifest.get("blockTypes"), list) or not manifest["blockTypes"]:
                    raise ValueError("Invalid manifest")
                graph = generate_graph(session, index, manifest)
            trigger = graph.trigger()
            if any(other.trigger() == trigger for i, other in session.graphs.items() if i != index):
                raise HTTPException(409, "Две карточки редакции используют один внешний вход.")
            session.graphs[index] = graph
            target = (service_id, trigger)
            workflow_id = request.workflow_id or session.workflow_ids.get(target) or uuid5(session.id, f"{service_id}/{trigger}")
            response = client.put(
                f"/v1/workflow/{workflow_id}/graph",
                json={"serviceId": str(service_id), "blocks": [block.model_dump() for block in graph.blocks]},
            )
            if response.status_code == 422:
                session.graphs.pop(index, None)
                details = response.json()
                raise HTTPException(422, details.get("message", "Валидатор отклонил граф."))
            if response.status_code in (404, 409):
                raise HTTPException(response.status_code, "Сценарий или сервис недоступен для этой публикации.")
            response.raise_for_status()
            saved = response.json()
            if saved.get("workflowId") != str(workflow_id) or saved.get("serviceId") != str(service_id):
                raise ValueError("Unexpected workflow")
        session.workflow_ids = {key: value for key, value in session.workflow_ids.items() if value != workflow_id}
        session.workflow_ids[target] = workflow_id
        return PublishedWorkflowDto(
            revision=request.revision, serviceId=service_id, workflowId=workflow_id, entryBlockId=graph.entryBlockId,
        )
    except (httpx.HTTPError, ValueError, AttributeError) as error:
        raise HTTPException(502, "Не удалось сохранить граф через валидатор.") from error
    finally:
        session.lock.release()


class ScenarioBuilderPublicationApi(BaseScenarioBuilderPublicationApi):
    async def publish_session_workflow(
        self, session_id: UUID, workflow_index: int, publish_workflow_request: PublishWorkflowRequest, user_id: UUID,
    ) -> PublishedWorkflowDto:
        owner = UUID(str(user_id))
        if not owner.int or not publish_workflow_request.service_id.int or (
            publish_workflow_request.workflow_id is not None and not publish_workflow_request.workflow_id.int
        ):
            raise HTTPException(422, "Идентификаторы должны быть ненулевыми.")
        session = owned_session(session_id, owner)
        return await run_in_threadpool(publish, session, workflow_index, publish_workflow_request)
