import json
import time
from http.cookiejar import CookieJar
from threading import local
from urllib.error import HTTPError, URLError
from urllib.request import HTTPCookieProcessor, Request, build_opener


DEFAULT_BASE_URL = "https://stage.system1.pro/api/scenario-builder"


class StageError(RuntimeError):
    def __init__(self, message, status=None):
        super().__init__(message)
        self.status = status


class CopilotClient:
    def __init__(self, base_url=DEFAULT_BASE_URL, timeout=600):
        self.base_url = base_url.rstrip("/")
        self.timeout = timeout
        self._thread = local()

    def request(self, method, path, body=None, timeout=None):
        data = json.dumps(body, ensure_ascii=False).encode("utf-8") if method == "POST" else None
        request = Request(self.base_url + path, data=data, method=method,
                          headers={"Content-Type": "application/json", "Accept": "application/json"})
        try:
            if not hasattr(self._thread, "opener"):
                self._thread.opener = build_opener(HTTPCookieProcessor(CookieJar()))
            with self._thread.opener.open(request, timeout=timeout or self.timeout) as response:
                result = json.load(response)
        except HTTPError as error:
            detail = error.read(1000).decode("utf-8", errors="replace")
            raise StageError(f"HTTP {error.code}: {detail}", error.code) from None
        except (URLError, TimeoutError, OSError, ValueError) as error:
            raise StageError(f"{type(error).__name__}: {error}") from None
        if not isinstance(result, dict):
            raise StageError("Copilot returned an invalid response object")
        return result

    def info(self):
        try:
            return self.request("GET", "/info", timeout=30)
        except StageError as error:
            if error.status != 404 or self.base_url.endswith("/api/scenario-builder"):
                raise
            return self.request("GET", "/api/scenario-builder/info", timeout=30)

    def create_session(self):
        return self.request("POST", "/beta/sessions", timeout=30)

    def snapshot(self, session_id):
        return self.request("GET", f"/beta/sessions/{session_id}", timeout=100)

    def submit(self, state, text):
        session_id = state["id"]
        path = f"/beta/sessions/{session_id}/messages"
        previous_count = len(state.get("dialog", []))
        try:
            return self.request("POST", path, {"text": text})
        except StageError as error:
            if error.status in (400, 401, 403, 404, 422):
                raise
            # A failed connection may still have delivered the POST. Recover the
            # completed reply if available without creating a duplicate turn.
            for attempt in range(3):
                time.sleep(3 * (attempt + 1))
                try:
                    current = self.snapshot(session_id)
                except StageError:
                    continue
                dialog = current.get("dialog", [])
                if (len(dialog) > previous_count and dialog[-1].get("role") == "assistant"
                        and any(item.get("role") == "user" and item.get("content") == text
                                for item in dialog[previous_count:])):
                    return current
            raise StageError(f"Turn failed or its outcome is uncertain: {error}", error.status) from error
