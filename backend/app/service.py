from typing import Any

from sqlalchemy.orm import Session

from app.agent_client import AgentError, call_agent
from app.models import AuditEvent, Node
from app.schemas import RouteCreate, TunnelCreate


def audit(
    session: Session,
    *,
    node: Node,
    action: str,
    resource: str | None,
    outcome: str,
    details: dict[str, Any] | None = None,
    error_summary: str | None = None,
) -> None:
    session.add(AuditEvent(
        actor="admin",
        node_id=node.id,
        action=action,
        resource=resource,
        outcome=outcome,
        details=details or {},
        error_summary=error_summary,
    ))


def tunnel_list(session: Session, node: Node) -> Any:
    return call_agent(node, "GET", "/v1/tunnels")


def tunnel_create(session: Session, node: Node, request: TunnelCreate) -> Any:
    payload = request.model_dump(mode="json", exclude_none=True)
    try:
        result = call_agent(node, "POST", "/v1/tunnels", payload)
    except AgentError as exc:
        audit(session, node=node, action="tunnel.create", resource=request.name, outcome="failure",
              details={"type": request.type.value}, error_summary=str(exc))
        session.commit()
        raise
    audit(session, node=node, action="tunnel.create", resource=request.name, outcome="success",
          details={"type": request.type.value, "mtu": request.mtu})
    session.commit()
    return result


def tunnel_delete(session: Session, node: Node, name: str) -> Any:
    try:
        result = call_agent(node, "DELETE", f"/v1/tunnels/{name}")
    except AgentError as exc:
        audit(session, node=node, action="tunnel.delete", resource=name, outcome="failure",
              error_summary=str(exc))
        session.commit()
        raise
    audit(session, node=node, action="tunnel.delete", resource=name, outcome="success")
    session.commit()
    return result


def route_list(session: Session, node: Node) -> Any:
    return call_agent(node, "GET", "/v1/routes")


def route_create(session: Session, node: Node, request: RouteCreate) -> Any:
    payload = request.model_dump(mode="json")
    try:
        result = call_agent(node, "POST", "/v1/routes", payload)
    except AgentError as exc:
        audit(session, node=node, action="route.create", resource=request.destination, outcome="failure",
              details={"table": request.table, "device": request.device}, error_summary=str(exc))
        session.commit()
        raise
    audit(session, node=node, action="route.create", resource=request.destination, outcome="success",
          details={"table": request.table, "device": request.device, "metric": request.metric})
    session.commit()
    return result


def route_delete(session: Session, node: Node, request: RouteCreate) -> Any:
    payload = request.model_dump(mode="json")
    try:
        result = call_agent(node, "DELETE", "/v1/routes", payload)
    except AgentError as exc:
        audit(session, node=node, action="route.delete", resource=request.destination, outcome="failure",
              details={"table": request.table, "device": request.device}, error_summary=str(exc))
        session.commit()
        raise
    audit(session, node=node, action="route.delete", resource=request.destination, outcome="success",
          details={"table": request.table, "device": request.device})
    session.commit()
    return result
