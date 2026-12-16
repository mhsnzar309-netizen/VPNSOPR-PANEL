from collections.abc import Generator
import base64

import pytest
from cryptography.fernet import Fernet
from fastapi.testclient import TestClient
from sqlalchemy import create_engine, select
from sqlalchemy.orm import sessionmaker
from sqlalchemy.pool import StaticPool

from app.database import get_session
from app.main import app
from app.models import AuditEvent, Base, Node


@pytest.fixture
def api_client(monkeypatch: pytest.MonkeyPatch) -> Generator[tuple[TestClient, sessionmaker], None, None]:
    monkeypatch.setenv("ADMIN_API_TOKEN", "test-admin-token-with-enough-entropy")
    monkeypatch.setenv("NODE_TOKEN_ENCRYPTION_KEY", Fernet.generate_key().decode())
    engine = create_engine(
        "sqlite://",
        connect_args={"check_same_thread": False},
        poolclass=StaticPool,
    )
    Base.metadata.create_all(engine)
    test_sessions = sessionmaker(bind=engine, autoflush=False, expire_on_commit=False)

    def override_session() -> Generator:
        with test_sessions() as session:
            yield session

    app.dependency_overrides[get_session] = override_session
    with TestClient(app) as client:
        yield client, test_sessions
    app.dependency_overrides.clear()
    engine.dispose()


def admin_headers() -> dict[str, str]:
    return {"Authorization": "Bearer test-admin-token-with-enough-entropy"}


def add_node(client: TestClient) -> dict:
    response = client.post(
        "/api/v1/nodes",
        headers=admin_headers(),
        json={"name": "edge-01", "agent_url": "https://192.0.2.12:9443"},
    )
    assert response.status_code == 201, response.text
    return response.json()


def test_health_is_live_without_credentials(api_client: tuple[TestClient, sessionmaker]) -> None:
    client, _ = api_client
    response = client.get("/healthz")
    assert response.status_code == 200
    assert response.json() == {"status": "ok"}


def test_node_token_is_returned_once_and_encrypted_at_rest(api_client: tuple[TestClient, sessionmaker]) -> None:
    client, sessions = api_client
    created = add_node(client)
    assert len(created["agent_token"]) >= 32

    with sessions() as session:
        stored = session.get(Node, created["id"])
        assert stored is not None
        assert created["agent_token"] not in stored.agent_token_ciphertext
        assert stored.agent_token_ciphertext.startswith("gAAAA")

    listed = client.get("/api/v1/nodes", headers=admin_headers())
    assert listed.status_code == 200
    assert "agent_token" not in listed.json()[0]


def test_node_registration_requires_https(api_client: tuple[TestClient, sessionmaker]) -> None:
    client, _ = api_client
    response = client.post(
        "/api/v1/nodes",
        headers=admin_headers(),
        json={"name": "edge-plain", "agent_url": "http://192.0.2.12:9443"},
    )
    assert response.status_code == 422


def test_admin_routes_reject_invalid_bearer(api_client: tuple[TestClient, sessionmaker]) -> None:
    client, _ = api_client
    response = client.get("/api/v1/nodes", headers={"Authorization": "Bearer wrong"})
    assert response.status_code == 401


def test_disable_node_blocks_tunnel_access(api_client: tuple[TestClient, sessionmaker]) -> None:
    client, _ = api_client
    node = add_node(client)
    disabled = client.delete(f"/api/v1/nodes/{node['id']}", headers=admin_headers())
    assert disabled.status_code == 204
    tunnels = client.get(f"/api/v1/nodes/{node['id']}/tunnels", headers=admin_headers())
    assert tunnels.status_code == 404


def test_tunnel_create_is_audited_without_secrets(
    api_client: tuple[TestClient, sessionmaker], monkeypatch: pytest.MonkeyPatch
) -> None:
    client, sessions = api_client
    node = add_node(client)

    def fake_call_agent(_node: Node, method: str, path: str, payload: dict | None = None) -> dict:
        assert method == "POST"
        assert path == "/v1/tunnels"
        return {"name": payload["name"], "type": payload["type"], "mtu": payload["mtu"]}

    monkeypatch.setattr("app.service.call_agent", fake_call_agent)
    response = client.post(
        f"/api/v1/nodes/{node['id']}/tunnels",
        headers=admin_headers(),
        json={
            "type": "gre",
            "name": "gre-edge1",
            "local": "192.0.2.10",
            "remote": "198.51.100.20",
            "mtu": 1400,
            "addresses": ["10.20.0.1/30"],
        },
    )
    assert response.status_code == 201, response.text
    with sessions() as session:
        events = list(session.scalars(select(AuditEvent)))
        tunnel_events = [event for event in events if event.action == "tunnel.create"]
        assert len(tunnel_events) == 1
        assert tunnel_events[0].outcome == "success"
        assert tunnel_events[0].resource == "gre-edge1"
        assert "token" not in str(tunnel_events[0].details).lower()


def test_tunnel_schema_rejects_invalid_interface_name(api_client: tuple[TestClient, sessionmaker]) -> None:
    client, _ = api_client
    node = add_node(client)
    response = client.post(
        f"/api/v1/nodes/{node['id']}/tunnels",
        headers=admin_headers(),
        json={
            "type": "gre",
            "name": "gre0;reboot",
            "local": "192.0.2.10",
            "remote": "198.51.100.20",
        },
    )
    assert response.status_code == 422


def test_wireguard_validation_does_not_echo_private_key(api_client: tuple[TestClient, sessionmaker]) -> None:
    client, _ = api_client
    node = add_node(client)
    private_key = "private-key-must-not-be-reflected"
    public_key = base64.b64encode(b"p" * 32).decode()
    response = client.post(
        f"/api/v1/nodes/{node['id']}/tunnels",
        headers=admin_headers(),
        json={
            "type": "wireguard",
            "name": "wg-edge1",
            "private_key": private_key,
            "peers": [{"public_key": public_key, "allowed_ips": ["10.20.0.2/32"]}],
        },
    )
    assert response.status_code == 422
    assert private_key not in response.text


def test_route_api_uses_custom_tables_and_audits_changes(
    api_client: tuple[TestClient, sessionmaker], monkeypatch: pytest.MonkeyPatch
) -> None:
    client, sessions = api_client
    node = add_node(client)

    def fake_call_agent(_node: Node, method: str, path: str, payload: dict | None = None) -> dict:
        assert path == "/v1/routes"
        if method == "GET":
            return []
        if method == "POST":
            return payload
        if method == "DELETE":
            return {"ok": True}
        raise AssertionError(method)

    monkeypatch.setattr("app.service.call_agent", fake_call_agent)
    route = {
        "destination": "10.20.0.1/24",
        "gateway": "192.0.2.1",
        "device": "wg-edge1",
        "table": 100,
        "metric": 25,
    }
    created = client.post(f"/api/v1/nodes/{node['id']}/routes", headers=admin_headers(), json=route)
    assert created.status_code == 201, created.text
    assert created.json()["destination"] == "10.20.0.0/24"

    listed = client.get(f"/api/v1/nodes/{node['id']}/routes", headers=admin_headers())
    assert listed.status_code == 200

    deleted = client.request("DELETE", f"/api/v1/nodes/{node['id']}/routes", headers=admin_headers(), json=route)
    assert deleted.status_code == 204
    with sessions() as session:
        actions = [event.action for event in session.scalars(select(AuditEvent))]
        assert actions.count("route.create") == 1
        assert actions.count("route.delete") == 1


def test_route_api_rejects_default_route(api_client: tuple[TestClient, sessionmaker]) -> None:
    client, _ = api_client
    node = add_node(client)
    response = client.post(
        f"/api/v1/nodes/{node['id']}/routes",
        headers=admin_headers(),
        json={"destination": "0.0.0.0/0", "device": "eth0", "table": 100},
    )
    assert response.status_code == 422
    assert "default routes" in response.json()["detail"]


def test_node_metrics_are_proxied_from_agent(
    api_client: tuple[TestClient, sessionmaker], monkeypatch: pytest.MonkeyPatch
) -> None:
    client, _ = api_client
    node = add_node(client)
    expected = {"hostname": "edge-01", "cpu_cores": 1, "memory_total_bytes": 1024}

    def fake_call_agent(_node: Node, method: str, path: str, payload: dict | None = None) -> dict:
        assert method == "GET"
        assert path == "/v1/metrics"
        return expected

    monkeypatch.setattr("app.main.call_agent", fake_call_agent)
    response = client.get(f"/api/v1/nodes/{node['id']}/metrics", headers=admin_headers())
    assert response.status_code == 200
    assert response.json() == expected


def test_studio_scopes_and_revocation(api_client):
    client, sessions = api_client
    def create(name):
        result = client.post('/api/v1/resellers', json={'name':name}, headers=admin_headers())
        return {'Authorization':'Bearer '+result.json()['token']}
    one, two = create('one'), create('two')
    data = {'name':'profile','config':{'outbounds':[{'protocol':'freedom'}]}}
    key = client.post('/api/v1/profiles', json=data, headers=one).json()['id']
    assert client.get('/api/v1/profiles/'+key, headers=one).json() == data['config']
    assert client.get('/api/v1/profiles/'+key, headers=two).status_code == 404
    assert client.delete('/api/v1/studio/'+key, headers=two).status_code == 404
    assert client.get('/api/v1/nodes', headers=one).status_code == 401
    actor = client.get('/api/v1/studio', headers=one).json()['actor']
    assert client.delete('/api/v1/studio/'+actor, headers=admin_headers()).status_code == 200
    assert client.get('/api/v1/studio', headers=one).status_code == 401
