from dataclasses import dataclass
import os


@dataclass(frozen=True)
class Settings:
    database_url: str
    admin_api_token: str
    node_token_encryption_key: str
    agent_ca_file: str
    master_client_cert_file: str
    master_client_key_file: str
    agent_timeout_seconds: float

    @classmethod
    def from_env(cls) -> "Settings":
        return cls(
            database_url=os.getenv("DATABASE_URL", "sqlite:///./vpnsopr.db"),
            admin_api_token=os.getenv("ADMIN_API_TOKEN", ""),
            node_token_encryption_key=os.getenv("NODE_TOKEN_ENCRYPTION_KEY", ""),
            agent_ca_file=os.getenv("MASTER_AGENT_CA_FILE", ""),
            master_client_cert_file=os.getenv("MASTER_CLIENT_CERT_FILE", ""),
            master_client_key_file=os.getenv("MASTER_CLIENT_KEY_FILE", ""),
            agent_timeout_seconds=float(os.getenv("AGENT_REQUEST_TIMEOUT_SECONDS", "10")),
        )


settings = Settings.from_env
