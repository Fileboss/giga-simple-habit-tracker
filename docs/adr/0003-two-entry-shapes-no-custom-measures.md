# Two entry shapes, no custom measures

*A third shape, the night, was added since: see [ADR 4](0004-a-night-belongs-to-the-day-of-waking-up.md). The rest holds.*

An entry is either a session (activity, subject, optional duration) or a meal (slot, menu, estimated
calories). Activities are free to add, but they all share the session shape: distances, pages or
weights go in the note and get no statistics. Letting each activity define its own fields is what most
trackers do, and it would push configuration into the forms, the statistics and the MCP tools alike.
