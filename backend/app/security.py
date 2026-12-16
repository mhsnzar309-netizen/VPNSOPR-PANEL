import hmac
import secrets

from cryptography.fernet import Fernet, InvalidToken
from fastapi import Depends, HTTPException, status
from fastapi.security import HTTPAuthorizationCredentials, HTTPBearer
from sqlalchemy.orm import Session

from app.config import settings
from app.database import get_session
from app.models import Node


bearer_scheme = HTTPBearer(auto_error=False)


def require_admin(credentials: HTTPAuthorizationCredentials | None = Depends(bearer_scheme)) -> str:
    configured = settings().admin_api_token
    if not configured:
        raise HTTPException(status_code=503, detail="admin authentication is not configured")
    supplied = credentials.credentials if credentials else ""
    if not hmac.compare_digest(supplied, configured):
        raise HTTPException(status_code=status.HTTP_401_UNAUTHORIZED, detail="invalid bearer token")
    return "admin"


def _fernet() -> Fernet:
    key = settings().node_token_encryption_key
    if not key:
        raise RuntimeError("NODE_TOKEN_ENCRYPTION_KEY is not configured")
    try:
        return Fernet(key.encode())
    except (ValueError, TypeError) as exc:
        raise RuntimeError("NODE_TOKEN_ENCRYPTION_KEY is not a valid Fernet key") from exc


def issue_agent_token() -> tuple[str, str]:
    token = secrets.token_urlsafe(48)
    ciphertext = _fernet().encrypt(token.encode()).decode()
    return token, ciphertext


def decrypt_agent_token(node: Node) -> str:
    try:
        return _fernet().decrypt(node.agent_token_ciphertext.encode()).decode()
    except InvalidToken as exc:
        raise RuntimeError("stored Node token cannot be decrypted; check encryption key") from exc


def get_node(session: Session, node_id: str) -> Node:
    node = session.get(Node, node_id)
    if node is None or not node.enabled:
        raise HTTPException(status_code=404, detail="Node not found or disabled")
    return node


def require_admin_session(
    _actor: str = Depends(require_admin),
    session: Session = Depends(get_session),
) -> Session:
    return session
