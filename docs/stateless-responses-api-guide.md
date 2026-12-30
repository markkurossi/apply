# Stateless `/v1/responses` API Guide

When operating the `/v1/responses` endpoint (compatible with Mistral
AI at `https://api.mistral.ai/v1/responses` and OpenAI at
`https://api.openai.com/v1/responses`) in **stateless mode**, the
server does not retain conversation history between requests.

To maintain context across turns, you must:

1. Set `"store": false` (optional, prevents server-side persistence).
2. Omit `previous_response_id`.
3. Pass the entire chronological conversation history—including system
   instructions, user messages, assistant responses, tool calls, and
   tool outputs—inside the `input` array on every request.

---

## 1. System Prompt

In the `/v1/responses` schema, system-level instructions can be
provided in two ways:

* **Method A (Recommended):** Use the top-level `instructions` string
  parameter.

* **Method B (Inline):** Place a message object with `"role":
  "system"` (or `"role": "developer"`) as the first element of the
  `input` array.

### JSON Payload Example (Top-Level `instructions`)

```json
{
  "model": "mistral-small-latest",
  "store": false,
  "instructions": "You are a concise technical assistant. Always answer in bullet points.",
  "input": [
    {
      "role": "user",
      "content": "What are the benefits of stateless APIs?"
    }
  ]
}
```

### JSON Payload Example (Inline `system` Role)

```json
{
  "model": "mistral-small-latest",
  "store": false,
  "input": [
    {
      "role": "system",
      "content": "You are a concise technical assistant. Always answer in bullet points."
    },
    {
      "role": "user",
      "content": "What are the benefits of stateless APIs?"
    }
  ]
}
```

Initial request:

```go
response, err := client.Responses.New(ctx, openai.ResponseNewParams{
    Model: model,
    Input: []openai.ResponseInputItem{
        {
            // Developer instructions
            Role:    "developer",
            Content: systemPrompt,
        },
        {
            Role:    "user",
            Content: userMessage,
        },
    },
})
```

Subsequent requests:

```go
response, err := client.Responses.New(ctx, openai.ResponseNewParams{
    Model:            model,
    PreviousResponseID: previousResponseID,
    Input: []openai.ResponseInputItem{
        {
            Role:    "user",
            Content: userMessage,
        },
    },
})
```

The distinction:
- system: traditionally used for high-priority instructions. Still
  accepted by the Responses API.
- developer: intended for instructions supplied by the application
  developer. Preferred for new integrations.
- user: end-user requests.

---

## 2. User and Assistant Turns

For multi-turn conversations, maintain a local list of message
items. Each item requires a `role` (`"user"` or `"assistant"`) and
`content`. Append each new user prompt and each returned assistant
reply in strict chronological order.

### JSON Payload Example (Turn 2)

```json
{
  "model": "mistral-small-latest",
  "store": false,
  "instructions": "You are a helpful Python tutor.",
  "input": [
    {
      "role": "user",
      "content": "How do I create a virtual environment?"
    },
    {
      "role": "assistant",
      "content": "Run `python -m venv .venv` in your terminal."
    },
    {
      "role": "user",
      "content": "How do I activate it on Linux?"
    }
  ]
}
```

### Python SDK Implementation

```python
import os
from openai import OpenAI

client = OpenAI(
    api_key=os.environ["MISTRAL_API_KEY"],
    base_url="https://api.mistral.ai/v1",
)

SYSTEM_PROMPT = "You are a helpful Python tutor."
history = []


def chat(user_message: str) -> str:
    # 1. Append the new user turn
    history.append({"role": "user", "content": user_message})

    # 2. Send the full history array
    response = client.responses.create(
        model="mistral-small-latest",
        store=False,
        instructions=SYSTEM_PROMPT,
        input=history,
    )

    # 3. Extract and store the assistant's reply for future turns
    assistant_reply = response.output_text
    history.append({"role": "assistant", "content": assistant_reply})

    return assistant_reply


print(chat("How do I create a virtual environment?"))
print(chat("How do I activate it on Linux?"))
```

---

## 3. Tool Calls (Function Calling)

In a stateless loop, tool execution requires two API calls per tool
round-trip:

1. **Request 1:** Send `tools` definitions and the `input`
   history. The model responds with an `output` array containing one
   or more items with `"type": "function_call"`.
2. **Local Execution:** Your application parses `name`, `arguments`,
   and `call_id` from each `function_call` item and runs your local
   code.
3. **Request 2:** Append **both** the model's `function_call` item(s)
   **and** your corresponding `function_call_output` item(s) to the
   `input` array, then call `/v1/responses` again to get the final
   natural-language answer.

### Step-by-Step JSON Payloads

#### Request 1: Initial Prompt with Tool Definition

```json
{
  "model": "mistral-small-latest",
  "store": false,
  "instructions": "Use the provided tools to answer weather questions.",
  "tools": [
    {
      "type": "function",
      "name": "get_current_weather",
      "description": "Get the current temperature for a given city.",
      "parameters": {
        "type": "object",
        "properties": {
          "city": {
            "type": "string",
            "description": "The city name, e.g., Warsaw"
          }
        },
        "required": ["city"]
      }
    }
  ],
  "input": [
    {
      "role": "user",
      "content": "What is the weather in Warsaw right now?"
    }
  ]
}
```

#### Response 1: Model Requests a Tool Call

The API returns a `function_call` object inside `response.output`:

```json
{
  "id": "resp_01abc123",
  "object": "response",
  "output": [
    {
      "type": "function_call",
      "id": "fc_987654",
      "call_id": "call_xyz789",
      "name": "get_current_weather",
      "arguments": "{\"city\": \"Warsaw\"}"
    }
  ]
}
```

#### Request 2: Passing the Tool Call and Output Back

Include the original user message, the exact `function_call` object
returned in Response 1, and a `function_call_output` object matching
`call_id`:

```json
{
  "model": "mistral-small-latest",
  "store": false,
  "instructions": "Use the provided tools to answer weather questions.",
  "tools": [
    {
      "type": "function",
      "name": "get_current_weather",
      "description": "Get the current temperature for a given city.",
      "parameters": {
        "type": "object",
        "properties": {
          "city": {
            "type": "string",
            "description": "The city name, e.g., Warsaw"
          }
        },
        "required": ["city"]
      }
    }
  ],
  "input": [
    {
      "role": "user",
      "content": "What is the weather in Warsaw right now?"
    },
    {
      "type": "function_call",
      "call_id": "call_xyz789",
      "name": "get_current_weather",
      "arguments": "{\"city\": \"Warsaw\"}"
    },
    {
      "type": "function_call_output",
      "call_id": "call_xyz789",
      "output": "{\"temperature_c\": 4, \"condition\": \"Cloudy\"}"
    }
  ]
}
```

---

## 4. Complete End-to-End Python Implementation

This complete script combines system instructions, multi-turn history,
and a tool-execution loop in a strictly stateless setup.

```python
import json
import os
from openai import OpenAI

client = OpenAI(
    api_key=os.environ["MISTRAL_API_KEY"],
    base_url="https://api.mistral.ai/v1",
)

MODEL = "mistral-small-latest"
SYSTEM_PROMPT = "You are a helpful assistant. Use tools when needed."

# 1. Define local Python functions
def get_current_weather(city: str) -> str:
    # Simulated weather lookup
    data = {"city": city, "temperature_c": 4, "condition": "Cloudy"}
    return json.dumps(data)


AVAILABLE_FUNCTIONS = {
    "get_current_weather": get_current_weather,
}

# 2. Define tool schemas for the API
TOOLS = [
    {
        "type": "function",
        "name": "get_current_weather",
        "description": "Get the current temperature and condition for a city.",
        "parameters": {
            "type": "object",
            "properties": {
                "city": {
                    "type": "string",
                    "description": "The name of the city.",
                }
            },
            "required": ["city"],
        },
    }
]


def run_turn(user_prompt: str, history: list) -> str:
    """Executes a user turn, handling any intermediate tool calls statelessly."""
    history.append({"role": "user", "content": user_prompt})

    while True:
        response = client.responses.create(
            model=MODEL,
            store=False,
            instructions=SYSTEM_PROMPT,
            tools=TOOLS,
            input=history,
        )

        # Check if the model requested any function calls
        tool_calls = [
            item for item in response.output if item.type == "function_call"
        ]

        if not tool_calls:
            # Final assistant text response reached
            assistant_text = response.output_text
            history.append({"role": "assistant", "content": assistant_text})
            return assistant_text

        # Process every requested tool call in this step
        for call in tool_calls:
            # 1. Append the model's function_call item to history
            history.append(
                {
                    "type": "function_call",
                    "call_id": call.call_id,
                    "name": call.name,
                    "arguments": call.arguments,
                }
            )

            # 2. Execute the local function
            func = AVAILABLE_FUNCTIONS.get(call.name)
            if func:
                args = json.loads(call.arguments)
                result_str = func(**args)
            else:
                result_str = json.dumps({"error": f"Unknown tool: {call.name}"})

            # 3. Append the function_call_output item matching call_id
            history.append(
                {
                    "type": "function_call_output",
                    "call_id": call.call_id,
                    "output": result_str,
                }
            )


if __name__ == "__main__":
    conversation_history = []

    # Turn 1: Triggers a tool call
    reply_1 = run_turn("What is the weather in Warsaw?", conversation_history)
    print("Assistant:", reply_1)

    # Turn 2: Uses prior context (both tool result and Turn 1 reply)
    reply_2 = run_turn("Should I wear a heavy coat there?", conversation_history)
    print("Assistant:", reply_2)
```

---

## Key Rules & Common Pitfalls

* **`call_id` Matching:** Every `function_call_output` item **must**
  include the exact `call_id` string from the corresponding
  `function_call` item (do not confuse `call_id` with the item's
  `id`).
* **Stringified JSON:** Both `arguments` (in `function_call`) and
  `output` (in `function_call_output`) must be serialized JSON
  strings, not raw dictionaries.
* **Parallel Tool Calls:** If the model emits multiple `function_call`
  items in a single response, append all of those `function_call`
  items and all corresponding `function_call_output` items to `input`
  before making the next API request.
* **Stateless Enforcement:** Explicitly passing `"store": false`
  ensures no response state is retained on the server and confirms
  your application relies solely on the `input` array.
