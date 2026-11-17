# System storage and uploads

System provides administrator/session management, roles and route permissions,
departments, menu overrides, dictionaries, settings, storage configurations,
uploads, operation logs and login logs.

The Storage page supports any number of named `local` and `s3` configurations.
Local directories may be absolute or relative to `AULA_ROOT`. Each S3
configuration has its own bucket, endpoint, region, path style, credentials,
object prefix and optional public/CDN URL. System reuses the Runa local and S3
drivers; it does not implement another cloud storage client.

Storage credentials are saved as entered and returned to authorized storage
administrators, including in the edit form as plain text. They are excluded
from the upload-choice endpoint, frontend configuration and upload tickets.
The public/CDN URL is optional: without one, completed files are read through
the application's file endpoint, which also works with private S3 buckets.

## System upload settings

Open **System → Upload settings** to choose:

- Default storage, including the existing application `public` disk.
- Upload method: through the backend, or directly to S3.
- Maximum file size, from 1 to 100 MiB.
- Allowed file extensions.

Local storage uses backend upload. S3 supports both methods. Choices take
effect on the next upload without restarting or reloading the application.
The test-upload field exercises the same Lumi upload service as other pages.

Changing the default affects new uploads. Completed files retain their named
storage and path. A referenced storage cannot be deleted, and the current
default cannot be disabled or deleted. Object location fields are immutable;
create another storage to move new uploads elsewhere. Credentials, title,
enabled state and public/CDN URL remain editable.

Knowledge documents continue to use their separate private storage flow.
Changing the public upload default does not move existing knowledge files.

## Lumi transport

The System extension configures Lumi's native `upload.sign` service:

1. `POST /api/admin/upload/sign` authenticates the administrator and validates
   filename, extension, declared type and size. It creates a 15-minute ticket.
2. For backend mode, the ticket points at a limited backend PUT endpoint.
   For S3 mode, Runa `Disk.SignPut` signs a staging object and the browser sends
   the bytes directly to S3. Lumi sends no application credentials to S3.
3. `POST /api/admin/upload/complete` checks the ticket owner, expiration and
   actual object size/type, then publishes the file at a different object key.
   The S3 copy requires the verified ETag, so a concurrent replacement is
   rejected. Reusing a signed staging URL cannot replace a published file.
4. Completion returns Lumi's `{ data: { url, name, size, type } }` result,
   together with the storage name, file identifier and object path.

Grant `system.upload.sign` and `system.upload.complete` for the native Lumi
flow. The existing multipart `POST /api/admin/upload` remains available under
`system.upload.create` and uses the selected default storage. Other permissions
follow route names, including `system.storage.*` and `system.config.show/edit`.

Direct upload requires bucket CORS for the application's origin. For example:

```json
[
  {
    "AllowedOrigins": ["https://admin.example.com"],
    "AllowedMethods": ["PUT"],
    "AllowedHeaders": ["*"],
    "ExposeHeaders": ["ETag"],
    "MaxAgeSeconds": 3600
  }
]
```

The server's S3 credentials need read, write, copy and delete access to the
configured prefix. A bucket lifecycle rule can expire abandoned `pending/`
objects after a day; completed objects live under `uploads/`.

Local and S3 flows are covered by integration tests. Browser verification uses
the embedded Lumi base and an S3 protocol fixture, including real cross-origin
PUTs and credential readback. Live cloud accounts are not part of this check.
