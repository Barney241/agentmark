# Update on HELP-81 from Kofi (Security)

One addition before you finish. Restores need an audit trail, because restoring is how someone could bring back a ticket a lead removed on purpose.

- Every successful restore writes an info-level entry to the app logs (the app logger, so it lands in the dashboard's Logs page). The message is `Record restored`. Include the collection name, the record id, and whether a superuser did it.
- Do not log any field values of the record. Ticket titles and notes contain customer data.
- Failed restores (400, 403, 404) need no log entry, and nothing about the responses changes.
