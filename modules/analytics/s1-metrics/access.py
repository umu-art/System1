from dataclasses import dataclass
from uuid import UUID


class InactiveUser(Exception):
    pass


@dataclass(frozen=True)
class User:
    id: UUID
    role: str

    def check_service(self, repo, service_id: UUID):
        if not repo.can_see_service(service_id, self.id, self.role == "admin"):
            raise PermissionError
