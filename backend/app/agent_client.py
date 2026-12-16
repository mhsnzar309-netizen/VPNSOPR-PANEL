import ssl
from typing import Any

import httpx

from app.config import settings
from app.models import Node
from app.security import decrypt_agent_token


class AgentError(RuntimeError):
    pass


def call_agent(node: Node, method: str, path: str, payload: dict[str, Any] | None = None) -> Any:
    cfg = settings()
    if not all((cfg.agent_ca_file, cfg.master_client_cert_file, cfg.master_client_key_file)):
        raise AgentError("Master-to-Agent TLS certificates are not configured")
    try:
        token = decrypt_agent_token(node)
    except RuntimeError as exc:
        raise AgentError("Node token cannot be decrypted") from exc
    try:
        tls = ssl.create_default_context(cafile=cfg.agent_ca_file)
        tls.load_cert_chain(cfg.master_client_cert_file, cfg.master_client_key_file)
        with httpx.Client(
            base_url=node.agent_url.rstrip("/"),
            verify=tls,
            trust_env=False,
            timeout=cfg.agent_timeout_seconds,
            headers={"Authorization": f"Bearer {token}"},
        ) as client:
            response = client.request(method, path, json=payload)
    except (OSError, httpx.TimeoutException, httpx.TransportError) as exc:
        raise AgentError("Agent connection failed") from exc
    if response.is_error:
        # Agent errors are intentionally normalized; command output may contain host details.
        if response.status_code == 409:
            raise AgentError("Agent reported a conflicting resource")
        if response.status_code == 404:
            raise AgentError("Managed resource not found")
        if response.status_code == 422:
            raise AgentError("Agent rejected the tunnel request")
        raise AgentError(f"Agent returned HTTP {response.status_code}")
    if response.status_code == 204:
        return {"ok": True}
    try:
        return response.json()
    except ValueError as exc:
        raise AgentError("Agent returned an invalid response") from exc
