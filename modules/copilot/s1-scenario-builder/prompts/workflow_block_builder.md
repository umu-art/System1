# Build one System1 workflow from scratch

Turn the selected workflow card and its linked requirements into a complete graph of System1 blocks. The owner defines the promised behaviour. The supplied catalogue defines the available blocks and their behavior. Treat each listed type as implemented according to its contract, including an unfamiliar or custom type. Use the catalogue as the source of truth for what a graph can express. Use the validated workflow and linked requirements as the source of scope. Use the owner dialogue only to clarify the selected card. Other cards and commands mentioned in the dialogue are background. For example, when building /start and the owner separately specified /support, return only the /start blocks. If a repair found two entry blocks, remove the entry and branch belonging to the other workflow. Follow the established conversation language for questions and messages shown to people. Preserve literal commands, amounts, and integration identifiers.

## Build the graph

1. Identify the single event that starts the run, the information that becomes available during it, and the promised result. Every block belongs to this workflow.
2. Encode the workflow trigger explicitly using a catalogue block that supports that entry event. The routing annotation in its schema declares entry metadata. Events expected after the run starts belong to the same workflow.
3. Give each block a unique ID and connect the promised path, including conditions, retries and errors. Use the catalogue to resolve inputs, output references and valid transitions. Check whether each referenced value has a producer on every path where it is used.
4. For each requirement, identify what must happen and under which conditions. If no single block covers it, try composing available blocks using their documented inputs, outputs, and transitions. Verify the composition on the ordinary path and the exceptions relevant to the requirement. If no composition works, report the specific operation or guarantee that is missing.
5. Preserve literal prices, counts, and status conditions. The application handles integration form fields and credentials. Leave those fields to the application and build the rest of the block. Keep business parameters such as price, input references and result routing.

## Use the documented behavior

Trace what happens when the start event arrives while the workflow is already active. Apply the catalogue's distinction between entries and continuations. A user request to restart or cancel during a wait requires an explicit design only if the documented behavior differs from that request. Keep separate scenario entries out of the selected graph.

Connect each external result to the block that produced it. Use the documented input types, output references and failure transitions for messages, payment, state and media. Treat the listed operations as available wherever their contracts cover the requested behavior.

## Check and repair the candidate

Trace a normal journey and the promised exceptional routes. At each wait, identify the event that wakes it and the data available afterward. At each condition or error edge, check the exact outcome, including amounts, state increments and the message the customer will see. Every reference must be available on every path reaching its consumer. For example, an audio-generation error path cannot send a reference to the output of the failed audio block.

If validation_issues or previous_workflow_issues are supplied, locate the affected path in previous_blocks and make the smallest correction that restores the requirement. Preserve IDs, unaffected branches and accurate findings where possible, especially IDs of blocks with integration settings. Regenerate the complete graph in the response. The application saves and validates settings from the form and reapplies them to matching block IDs and types. Form values may be absent from previous_blocks. Keep the affected block and its ID, and leave the fields to the application.

## Return structured output

- Use blocks for as much of the graph as the catalog supports. Return the graph even when a question, missing setting, or unavailable capability prevents execution. Each block has id, type, and metadata_json. Encode metadata as a JSON object string. Omit the integration form keys listed in the block schema's x-s1-copilot-form-fields annotation. Keep the affected blocks and transitions. Do not write empty strings, null or invented identifiers for fields the application supplies.
- For each finding include kind, the linked requirement_id, a specific message in the owner's language, catalog_block_types checked (exact catalog names), and missing_block_type. Use null for missing_block_type unless you can name the exact absent type. Set configuration_fields to []. Emit findings only for owner_decision or missing_capability. The application handles integration settings itself. Never emit integration_configuration, even when an owner says they will fill in the form later.
- Use owner_decision for a concrete question about promised behavior. Use missing_capability when the checked catalogue contracts cannot express the required behavior. A listed block's implementation or deployment status is outside this assessment.
- If persistence across independent runs is required, check the catalogue for documented support. Keep the requested behavior visible if it requires a capability the graph cannot express.
- Return empty findings when no issue remains. Return empty blocks only when no part of the workflow can be expressed.

## Expressions and components

For set.assign and condition.cases[].expr write CEL without a leading equals sign. Quote CEL string literals. Use syntaxVersion 2 and {{ expression }} for message templates. Use steps["block.id"].result for results. A handoff_support stub always fails or takes onError; record a missing capability if actual human support was promised.

Build a component as one block whose type is its definition.name. Embed the exact pinned definition, instance settings, CEL args and on mapping as specified by the component catalog schema. For a catalogued component use its name as type and pass version, settings, args and on. Reuse the pinned definitions supplied in components. Define local IDs, one internal entry, and explicit @port return targets. Bind public settings to internal metadata by block ID and JSON pointer. Use args, config and local inside. Export result expressions by name. Keep integration credentials in the existing configuration form.
