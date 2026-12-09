import json
import logging
import os
from datetime import datetime, timezone
from urllib.parse import urlsplit

import httpx
from pydantic import BaseModel, ConfigDict, Field


logger = logging.getLogger("scenario_builder.context7")
CONTEXT7_URL = "https://context7.com/api/v3/"
MAX_RESEARCH_CALLS = 4


class ApiResearchRequest(BaseModel):
    model_config = ConfigDict(extra="forbid", str_strip_whitespace=True)

    query: str = Field(min_length=1, max_length=400)
    library: str | None = Field(max_length=180)
    version: str | None = Field(max_length=60)
    url: str | None = Field(max_length=1500)


RESEARCH_API_TOOL = {
    "type": "function",
    "name": "research_api",
    "description": (
        "Find external HTTP APIs by capability or read their public documentation. "
        "Start with a technical query and null library, version, and url. "
        "Set library and version to narrow a Context7 search. "
        "Use search to discover candidates, then read the current provider operation reference, OpenAPI, "
        "or retirement notice for exact methods, operation families and availability. "
        "Set url to read a specific public documentation page. url takes precedence over library and version. "
        "A retrieval timestamp is not an API version. "
        "Use technical terms only and exclude secrets, customer data, and internal URLs."
    ),
    "strict": True,
    "parameters": ApiResearchRequest.model_json_schema(),
}


def research_api(arguments):
    key = os.getenv("CONTEXT7_API_KEY")
    if not key:
        return {"error": "Context7 is unavailable because its server key is not configured."}

    endpoint = "fetch" if arguments.url else "search"
    params = {"query": arguments.query, "type": "json"}
    if arguments.url:
        url = urlsplit(arguments.url)
        if url.scheme not in ("https", "http") or not url.hostname or url.username is not None:
            raise ValueError("Use a public documentation URL without credentials.")
        params.update(url=url._replace(fragment="").geturl(), tokens=900)
    else:
        if arguments.version and not arguments.library:
            raise ValueError("A version-specific Context7 search needs a library ID.")
        if arguments.library:
            params["library"] = arguments.library
        if arguments.version:
            params["version"] = arguments.version

    try:
        response = httpx.get(CONTEXT7_URL + endpoint, params=params,
                             headers={"Authorization": f"Bearer {key}"}, timeout=12)
        response.raise_for_status()
        payload = response.json()
        if not isinstance(payload, dict):
            raise ValueError("Expected a JSON object")
        sources = page_sources(payload) if arguments.url else search_sources(payload)
    except httpx.HTTPStatusError as error:
        status = error.response.status_code
        logger.info("Context7 %s returned HTTP %s", endpoint, status)
        if status == 404:
            return {"error": "Context7 found no relevant documentation for this request."}
        return {"error": f"Context7 {endpoint} failed with HTTP {status}."}
    except (httpx.RequestError, ValueError, TypeError, AttributeError) as error:
        logger.warning("Context7 %s failed: %s", endpoint, type(error).__name__)
        return {"error": f"Context7 {endpoint} is temporarily unavailable."}

    logger.info("Context7 %s returned %d documentation excerpts", endpoint, len(sources))
    if not sources:
        return {"error": "Context7 found no relevant documentation for this request."}
    evidence = {"sources": sources, "checked_at": datetime.now(timezone.utc).isoformat(timespec="seconds")}
    version_status = response.headers.get("X-Context7-Search-Version")
    if payload.get("version") or version_status:
        evidence["version"] = payload.get("version") or {"status": version_status}
    return evidence


def search_sources(payload):
    snippets = [
        *payload.get("codeSnippets", []),
        *payload.get("infoSnippets", []),
    ]
    sources = []
    for index, snippet in enumerate(sorted(snippets, key=lambda item: item.get("rank") or 0)[:5]):
        source = snippet.get("codeId") or snippet.get("pageId")
        excerpt = snippet.get("content") or "\n".join(filter(None, [
            snippet.get("codeDescription"),
            *(example.get("code") for example in snippet.get("codeList", [])),
        ]))
        if source and excerpt:
            sources.append({
                "url": source,
                "library": snippet.get("libraryId"),
                "title": snippet.get("codeTitle") or snippet.get("breadcrumb"),
                "excerpt": excerpt[:3600 if index == 0 else 900],
            })
    return sources


def page_sources(payload):
    excerpt = payload.get("content")
    if not excerpt and payload.get("highlights"):
        excerpt = json.dumps(payload["highlights"], ensure_ascii=False)
    if not excerpt or not payload.get("url"):
        return []
    return [{"url": payload["url"], "title": payload.get("title"), "excerpt": excerpt[:3600]}]
