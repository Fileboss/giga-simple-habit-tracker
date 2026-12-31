# The agent estimates calories, the app only stores them

Meals carry a calorie figure, but the app has no food database, no AI and no outgoing connection. The
agent works the figure out from the menu before calling the MCP tool, and the app stores what it
receives. A food database would have been more repeatable, but it is a product of its own to embed,
search and keep up to date, for menus described loosely in the first place.

## Consequences

- The figures are approximations, and two agents may give different ones for the same menu.
- The instruction to calculate first lives in the MCP tool description, so it is part of the product.
