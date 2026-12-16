import hashlib
import json
import os
import secrets
import uuid

import httpx
from fastapi import APIRouter, Depends, HTTPException
from pydantic import BaseModel, Field
from sqlalchemy import Column, String, Text, select
from sqlalchemy.orm import Session

from app.database import get_session
from app.models import Base, AuditEvent
from app.security import _fernet, require_admin, bearer_scheme, get_node
from app.agent_client import call_agent, AgentError
from app.schemas import TunnelCreate

router = APIRouter(prefix="/api/v1")


class Entry(Base):
    __tablename__ = "studio"
    id = Column(String(36), primary_key=True, default=lambda: str(uuid.uuid4()))
    owner = Column(String(36), nullable=False, index=True)
    kind = Column(String(16), nullable=False)
    name = Column(String(80), nullable=False)
    value = Column(Text, nullable=False)


def identity(auth=Depends(bearer_scheme), db: Session = Depends(get_session)):
    if auth and auth.credentials.startswith("rs_"):
        digest = hashlib.sha256(auth.credentials.encode()).hexdigest()
        row = db.scalar(select(Entry).filter_by(kind="reseller", value=digest))
        if row:
            return row.id
        raise HTTPException(401, "دسترسی نماینده معتبر نیست")
    return require_admin(auth)


def record(db, actor, action, item):
    db.add(AuditEvent(actor=actor, action=action, resource=item, outcome="success", details={}))
    db.commit()


class Named(BaseModel):
    name: str = Field(min_length=1, max_length=80)


class Profile(Named):
    config: dict


@router.get("/studio")
def studio(actor=Depends(identity), db: Session = Depends(get_session)):
    rows = db.scalars(select(Entry).filter_by(owner=actor))
    return {"actor": actor, "items": [dict(id=r.id, kind=r.kind, name=r.name) for r in rows]}


@router.post("/resellers")
def reseller(data: Named, actor=Depends(require_admin), db: Session = Depends(get_session)):
    token = "rs_" + secrets.token_urlsafe(36)
    row = Entry(kind="reseller", owner=actor, name=data.name,
                value=hashlib.sha256(token.encode()).hexdigest())
    db.add(row)
    db.flush()
    record(db, actor, "reseller.create", row.id)
    return {"token": token}


@router.post("/profiles")
def save(data: Profile, actor=Depends(identity), db: Session = Depends(get_session)):
    raw = json.dumps(data.config, allow_nan=False).encode()
    if len(raw) > 131072:
        raise HTTPException(413, "حداکثر ۱۲۸ کیلوبایت")
    outs = data.config.get("outbounds")
    if not isinstance(outs, list) or not outs:
        raise HTTPException(422, "حداقل یک Outbound لازم است")
    for key in ("inbounds", "outbounds"):
        items = data.config.get(key, [])
        if not isinstance(items, list) or any(not isinstance(x, dict) or
                not isinstance(x.get("protocol"), str) or not x["protocol"] or
                not isinstance(x.get("settings", {}), dict) for x in items):
            raise HTTPException(422, "ساختار پروتکل معتبر نیست")
    row = Entry(kind="profile", owner=actor, name=data.name, value=_fernet().encrypt(raw).decode())
    db.add(row)
    db.flush()
    record(db, actor, "profile.create", row.id)
    return {"id": row.id}


@router.get("/profiles/{key}")
def read(key: str, actor=Depends(identity), db: Session = Depends(get_session)):
    row = db.scalar(select(Entry).filter_by(id=key, owner=actor, kind="profile"))
    if not row:
        raise HTTPException(404)
    return json.loads(_fernet().decrypt(row.value.encode()))


@router.delete("/studio/{key}")
def remove(key: str, actor=Depends(identity), db: Session = Depends(get_session)):
    row = db.scalar(select(Entry).filter_by(id=key, owner=actor))
    if not row:
        raise HTTPException(404)
    db.delete(row)
    record(db, actor, row.kind + ".delete", key)
    return {"ok": True}


class Question(BaseModel):
    question: str = Field(min_length=1, max_length=3000)
    api_key: str = Field(min_length=10, max_length=512, repr=False)
    model: str = Field(default="gpt-4.1-mini", pattern=r"^[a-zA-Z0-9_.-]{1,80}$")


@router.post("/nodes/{node_id}/assistant")
def advise(node_id: str, body: Question, actor=Depends(require_admin), db: Session = Depends(get_session)):
    node = get_node(db, node_id)
    try:
        metrics = call_agent(node, "GET", "/v1/metrics")
    except AgentError as exc:
        raise HTTPException(502, str(exc)) from exc
    stats = {k: v for k, v in metrics.items() if isinstance(v, (int, float))}
    instruction = """Answer in Persian as JSON with answer (string) and tunnel (null or object).
    You cannot execute actions. Use numerical metrics as observations, not proof of reachability.
    Only if explicitly requested and all addresses are supplied, propose one side of a GRE,
    ipip, sit, gretap or vxlan link with fields type,name,local,remote,mtu,addresses (CIDR list),
    vni for vxlan. Never invent addresses. No keys, shell or credentials."""
    endpoint = os.getenv("AI_CHAT_URL", "https://api.openai.com/v1/chat/completions")
    if not endpoint.startswith("https://"):
        raise HTTPException(503, "HTTPS required")
    try:
        response = httpx.post(endpoint, timeout=35, trust_env=False,
            headers={"Authorization": "Bearer " + body.api_key},
            json={"model": body.model, "response_format": {"type": "json_object"},
                  "messages": [{"role": "system", "content": instruction},
                               {"role": "user", "content": json.dumps([stats, body.question])}]})
        response.raise_for_status()
        result = json.loads(response.json()["choices"][0]["message"]["content"])
        proposal = None
        if result.get("tunnel"):
            spec = TunnelCreate.model_validate(result["tunnel"])
            if spec.type in ("gre", "ipip", "sit", "gretap", "vxlan"):
                proposal = spec.model_dump(mode="json", exclude_none=True)
        answer = str(result["answer"])
    except (httpx.HTTPError, ValueError, KeyError, IndexError, TypeError, AttributeError):
        raise HTTPException(502, "اتصال یا پاسخ مدل معتبر نبود. کلید، مدل و مشخصات تونل را بررسی کنید") from None
    record(db, actor, "assistant.advice", node_id)
    return {"answer": answer, "tunnel": proposal}


@router.post("/nodes/{node_id}/tunnels/{name}/check")
def check(node_id: str, name: str, actor=Depends(require_admin), db: Session = Depends(get_session)):
    from app.schemas import IFNAME_RE
    if not IFNAME_RE.fullmatch(name):
        raise HTTPException(422)
    try:
        result = call_agent(get_node(db, node_id), "POST", f"/v1/tunnels/{name}/check")
    except AgentError as exc:
        raise HTTPException(502, str(exc)) from exc
    record(db, actor, "tunnel.check", node_id + "/" + name)
    return result
