from enum import StrEnum
from datetime import datetime
import base64
import binascii
import ipaddress
import re
from typing import Annotated

from pydantic import AnyHttpUrl, BaseModel, ConfigDict, Field, field_validator, model_validator


IFNAME_RE = re.compile(r"^[A-Za-z0-9_][A-Za-z0-9_.-]{0,14}$")


class TunnelType(StrEnum):
    wireguard = "wireguard"
    gre = "gre"
    ipip = "ipip"
    sit = "sit"
    vxlan = "vxlan"
    gretap = "gretap"
    xfrm = "xfrm"


class WireGuardPeer(BaseModel):
    public_key: Annotated[str, Field(min_length=43, max_length=44)]
    endpoint: Annotated[str | None, Field(max_length=80)] = None
    allowed_ips: list[str] = Field(min_length=1, max_length=64)
    persistent_keepalive: int = Field(default=0, ge=0, le=65535)

    @field_validator("public_key")
    @classmethod
    def validate_public_key(cls, value: str) -> str:
        try:
            decoded = base64.b64decode(value, validate=True)
        except (binascii.Error, ValueError) as exc:
            raise ValueError("public_key must be a base64 WireGuard key") from exc
        if len(decoded) != 32:
            raise ValueError("public_key must decode to 32 bytes")
        return value

    @field_validator("endpoint")
    @classmethod
    def validate_endpoint(cls, value: str | None) -> str | None:
        if value is None:
            return None
        try:
            host, port = value.rsplit(":", 1)
            bracketed = host.startswith("[") and host.endswith("]")
            if bracketed:
                host = host[1:-1]
            parsed_host = ipaddress.ip_address(host)
            port_number = int(port)
        except (ValueError, TypeError) as exc:
            raise ValueError("endpoint must be an IP literal and UDP port") from exc
        if parsed_host.version == 6 and not bracketed:
            raise ValueError("IPv6 endpoint literals must be enclosed in brackets")
        if not 1 <= port_number <= 65535:
            raise ValueError("endpoint port must be between 1 and 65535")
        # Keep the original IPv6 brackets for wg's host:port notation.
        return value

    @field_validator("allowed_ips")
    @classmethod
    def validate_allowed_ips(cls, values: list[str]) -> list[str]:
        parsed = [str(ipaddress.ip_network(value, strict=False)) for value in values]
        if len(set(parsed)) != len(parsed):
            raise ValueError("allowed_ips must be unique")
        return parsed


class NodeCreate(BaseModel):
    name: Annotated[str, Field(min_length=1, max_length=80, pattern=r"^[A-Za-z0-9_.-]+$")]
    agent_url: AnyHttpUrl

    @field_validator("agent_url")
    @classmethod
    def require_https(cls, value: AnyHttpUrl) -> AnyHttpUrl:
        if (value.scheme != "https" or value.username or value.password or value.query
                or value.fragment or value.path not in ("", "/")):
            raise ValueError("agent_url must be an HTTPS URL without credentials, query, or fragment")
        return value


class NodeView(BaseModel):
    model_config = ConfigDict(from_attributes=True)
    id: str
    name: str
    agent_url: str
    enabled: bool
    created_at: datetime


class NodeCreated(NodeView):
    agent_token: str
    setup_note: str = "Store this token in the Agent's root-owned environment file. It will not be shown again."


class TunnelCreate(BaseModel):
    type: TunnelType
    name: Annotated[str, Field(min_length=1, max_length=15)]
    local: str | None = None
    remote: str | None = None
    mtu: Annotated[int, Field(ge=576, le=9000)] = 1420
    addresses: list[str] = Field(default_factory=list, max_length=16)
    vni: int | None = Field(default=None, ge=1, le=16777215)
    if_id: int | None = Field(default=None, ge=1, le=4294967295)
    underlay: str | None = None
    private_key: Annotated[str | None, Field(default=None, repr=False, min_length=43, max_length=44)] = None
    listen_port: int | None = Field(default=None, ge=1, le=65535)
    peers: list[WireGuardPeer] = Field(default_factory=list, max_length=256)

    @field_validator("name", "underlay")
    @classmethod
    def validate_ifname(cls, value: str | None) -> str | None:
        if value is not None and not IFNAME_RE.fullmatch(value):
            raise ValueError("interface names must be 1-15 safe Linux interface characters")
        return value

    @field_validator("local", "remote")
    @classmethod
    def validate_ip(cls, value: str | None) -> str | None:
        if value is not None:
            return str(ipaddress.ip_address(value))
        return value

    @field_validator("addresses")
    @classmethod
    def validate_addresses(cls, values: list[str]) -> list[str]:
        parsed = [str(ipaddress.ip_interface(value)) for value in values]
        if len(set(parsed)) != len(parsed):
            raise ValueError("addresses must be unique")
        return parsed

    @model_validator(mode="after")
    def validate_type_fields(self) -> "TunnelCreate":
        if self.type in {TunnelType.gre, TunnelType.ipip, TunnelType.sit, TunnelType.gretap}:
            if not self.local or not self.remote:
                raise ValueError(f"{self.type} requires local and remote addresses")
            if ipaddress.ip_address(self.local).version != ipaddress.ip_address(self.remote).version:
                raise ValueError("local and remote address families must match")
            if self.type in {TunnelType.ipip, TunnelType.gretap} and ipaddress.ip_address(self.local).version != 4:
                raise ValueError(f"{self.type} supports IPv4 endpoints in this release")
        if self.type == TunnelType.vxlan:
            if self.vni is None:
                raise ValueError("vxlan requires vni")
            if self.local is None or self.remote is None:
                raise ValueError("vxlan requires local and remote IPv4 endpoints")
            if ipaddress.ip_address(self.local).version != 4 or ipaddress.ip_address(self.remote).version != 4:
                raise ValueError("vxlan endpoints must be IPv4 in this release")
        if self.type == TunnelType.xfrm and (self.if_id is None or self.underlay is None):
            raise ValueError("xfrm requires if_id and underlay")
        if self.type == TunnelType.wireguard:
            if self.private_key is None or not self.peers:
                raise ValueError("wireguard requires a private_key and at least one peer")
            try:
                private_key = base64.b64decode(self.private_key, validate=True)
            except (binascii.Error, ValueError) as exc:
                raise ValueError("private_key must be a base64 WireGuard key") from exc
            if len(private_key) != 32:
                raise ValueError("private_key must decode to 32 bytes")
        elif self.private_key is not None or self.peers or self.listen_port is not None:
            raise ValueError("private_key, listen_port, and peers are only valid for wireguard")
        if self.type != TunnelType.vxlan and self.vni is not None:
            raise ValueError("vni is only valid for vxlan")
        if self.type != TunnelType.xfrm and (self.if_id is not None or self.underlay is not None):
            raise ValueError("if_id and underlay are only valid for xfrm")
        return self


class RouteCreate(BaseModel):
    destination: str
    gateway: str | None = None
    device: str
    table: Annotated[int, Field(ge=1, le=252)]
    metric: Annotated[int, Field(ge=1, le=4294967295)] = 100

    @field_validator("destination")
    @classmethod
    def validate_destination(cls, value: str) -> str:
        network = ipaddress.ip_network(value, strict=False)
        if network.prefixlen == 0:
            raise ValueError("default routes are not supported by the safe routing API")
        return str(network)

    @field_validator("gateway")
    @classmethod
    def validate_gateway(cls, value: str | None) -> str | None:
        return str(ipaddress.ip_address(value)) if value is not None else None

    @field_validator("device")
    @classmethod
    def validate_device(cls, value: str) -> str:
        if not IFNAME_RE.fullmatch(value):
            raise ValueError("route requires a valid output interface")
        return value

    @model_validator(mode="after")
    def validate_family(self) -> "RouteCreate":
        if self.gateway is not None:
            destination_version = ipaddress.ip_network(self.destination).version
            if ipaddress.ip_address(self.gateway).version != destination_version:
                raise ValueError("gateway and destination address families must match")
        return self


class TunnelView(BaseModel):
    model_config = ConfigDict(extra="allow")
    name: str
    type: str


class ErrorResponse(BaseModel):
    detail: str
