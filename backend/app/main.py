from contextlib import asynccontextmanager
from pathlib import Path
import uuid

from fastapi import Depends, FastAPI, HTTPException, Response, status
from fastapi.exceptions import RequestValidationError
from fastapi.responses import JSONResponse
from fastapi.staticfiles import StaticFiles
from sqlalchemy import select
from sqlalchemy.exc import IntegrityError
from sqlalchemy.orm import Session

from app.agent_client import AgentError, call_agent
from app.config import settings
from app.studio import router
from app.database import get_session
from app.models import AuditEvent, Node
from app.schemas import NodeCreate, NodeCreated, NodeView, RouteCreate, TunnelCreate
from app.security import get_node, issue_agent_token, require_admin
from app.service import route_create, route_delete, route_list, tunnel_create, tunnel_delete, tunnel_list


@asynccontextmanager
async def lifespan(_app: FastAPI):
    # Database schema is managed with Alembic. Tests create isolated schemas directly.
    yield


app = FastAPI(
    title="VPNSOPR ULTIMATE Master API",
    version="0.1.0",
    description="فاز اول: مدیریت Node و تونل‌های کرنل لینوکس",
    lifespan=lifespan,
)


@app.exception_handler(RequestValidationError)
async def validation_error_handler(_request, exc: RequestValidationError) -> JSONResponse:
    # Never reflect request values: tunnel requests can contain private keys.
    messages = []
    for issue in exc.errors():
        location = ".".join(str(part) for part in issue.get("loc", ()) if part != "body")
        messages.append(f"{location}: {issue.get('msg', 'invalid value')}" if location else issue.get("msg", "invalid value"))
    return JSONResponse(status_code=422, content={"detail": "; ".join(messages)})


@app.get("/healthz", tags=["health"])
def health() -> dict[str, str]:
    return {"status": "ok"}


@app.get("/api/v1/nodes", response_model=list[NodeView], tags=["nodes"])
def list_nodes(
    _actor: str = Depends(require_admin),
    session: Session = Depends(get_session),
) -> list[Node]:
    return list(session.scalars(select(Node).order_by(Node.created_at.desc())))


@app.post("/api/v1/nodes", response_model=NodeCreated, status_code=status.HTTP_201_CREATED, tags=["nodes"])
def create_node(
    request: NodeCreate,
    _actor: str = Depends(require_admin),
    session: Session = Depends(get_session),
) -> dict:
    if not settings().node_token_encryption_key:
        raise HTTPException(status_code=503, detail="Node token encryption is not configured")
    try:
        token, ciphertext = issue_agent_token()
    except RuntimeError as exc:
        raise HTTPException(status_code=503, detail="Node token encryption key is invalid") from exc
    node = Node(
        id=str(uuid.uuid4()),
        name=request.name,
        agent_url=str(request.agent_url).rstrip("/"),
        agent_token_ciphertext=ciphertext,
        enabled=True,
    )
    session.add(node)
    session.add(AuditEvent(
        actor="admin",
        node_id=node.id,
        action="node.create",
        resource=node.name,
        outcome="success",
        details={"agent_url": node.agent_url},
    ))
    try:
        session.commit()
    except IntegrityError as exc:
        session.rollback()
        raise HTTPException(status_code=409, detail="Node name already exists") from exc
    session.refresh(node)
    return {
        "id": node.id,
        "name": node.name,
        "agent_url": node.agent_url,
        "enabled": node.enabled,
        "created_at": node.created_at,
        "agent_token": token,
    }


@app.delete("/api/v1/nodes/{node_id}", status_code=status.HTTP_204_NO_CONTENT, tags=["nodes"])
def disable_node(
    node_id: str,
    _actor: str = Depends(require_admin),
    session: Session = Depends(get_session),
) -> Response:
    node = session.get(Node, node_id)
    if node is None:
        raise HTTPException(status_code=404, detail="Node not found")
    node.enabled = False
    session.add(AuditEvent(
        actor="admin",
        node_id=node.id,
        action="node.disable",
        resource=node.name,
        outcome="success",
        details={},
    ))
    session.commit()
    return Response(status_code=status.HTTP_204_NO_CONTENT)


@app.get("/api/v1/nodes/{node_id}/tunnels", tags=["tunnels"])
def get_tunnels(
    node_id: str,
    _actor: str = Depends(require_admin),
    session: Session = Depends(get_session),
):
    node = get_node(session, node_id)
    try:
        return tunnel_list(session, node)
    except AgentError as exc:
        raise HTTPException(status_code=502, detail=str(exc)) from exc


@app.post("/api/v1/nodes/{node_id}/tunnels", status_code=status.HTTP_201_CREATED, tags=["tunnels"])
def post_tunnel(
    node_id: str,
    request: TunnelCreate,
    _actor: str = Depends(require_admin),
    session: Session = Depends(get_session),
):
    node = get_node(session, node_id)
    try:
        return tunnel_create(session, node, request)
    except AgentError as exc:
        code = 409 if "conflicting" in str(exc) else 502
        if "rejected" in str(exc):
            code = 422
        raise HTTPException(status_code=code, detail=str(exc)) from exc


@app.delete("/api/v1/nodes/{node_id}/tunnels/{name}", status_code=status.HTTP_204_NO_CONTENT, tags=["tunnels"])
def remove_tunnel(
    node_id: str,
    name: str,
    _actor: str = Depends(require_admin),
    session: Session = Depends(get_session),
) -> Response:
    node = get_node(session, node_id)
    try:
        tunnel_delete(session, node, name)
    except AgentError as exc:
        code = 404 if "not found" in str(exc) else 502
        raise HTTPException(status_code=code, detail=str(exc)) from exc
    return Response(status_code=status.HTTP_204_NO_CONTENT)


@app.get("/api/v1/nodes/{node_id}/routes", tags=["routing"])
def get_routes(
    node_id: str,
    _actor: str = Depends(require_admin),
    session: Session = Depends(get_session),
):
    node = get_node(session, node_id)
    try:
        return route_list(session, node)
    except AgentError as exc:
        raise HTTPException(status_code=502, detail=str(exc)) from exc


@app.post("/api/v1/nodes/{node_id}/routes", status_code=status.HTTP_201_CREATED, tags=["routing"])
def post_route(
    node_id: str,
    request: RouteCreate,
    _actor: str = Depends(require_admin),
    session: Session = Depends(get_session),
):
    node = get_node(session, node_id)
    try:
        return route_create(session, node, request)
    except AgentError as exc:
        code = 502
        if "conflicting" in str(exc):
            code = 409
        if "rejected" in str(exc):
            code = 422
        raise HTTPException(status_code=code, detail=str(exc)) from exc


@app.delete("/api/v1/nodes/{node_id}/routes", status_code=status.HTTP_204_NO_CONTENT, tags=["routing"])
def remove_route(
    node_id: str,
    request: RouteCreate,
    _actor: str = Depends(require_admin),
    session: Session = Depends(get_session),
) -> Response:
    node = get_node(session, node_id)
    try:
        route_delete(session, node, request)
    except AgentError as exc:
        code = 404 if "not found" in str(exc) else 502
        raise HTTPException(status_code=code, detail=str(exc)) from exc
    return Response(status_code=status.HTTP_204_NO_CONTENT)


@app.get("/api/v1/nodes/{node_id}/metrics", tags=["monitoring"])
def get_node_metrics(
    node_id: str,
    _actor: str = Depends(require_admin),
    session: Session = Depends(get_session),
):
    node = get_node(session, node_id)
    try:
        return call_agent(node, "GET", "/v1/metrics")
    except AgentError as exc:
        raise HTTPException(status_code=502, detail=str(exc)) from exc


app.include_router(router)

static_dir = Path(__file__).with_name("static")
if static_dir.is_dir():
    app.mount("/", StaticFiles(directory=static_dir, html=True), name="frontend")
