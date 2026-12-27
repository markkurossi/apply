;;
;; Copyright (c) 2026 Markku Rossi
;;
;; All rights reserved.
;;

(import (rnrs lists) (scheme help)
        (srfi 13)                       ; string-pad
        (srfi 28)                       ; format
        )

(display "Apply Scheme Agent") (newline)

;; TODO:
;;
;; 1) Create Scheme agent state object so that we can run multiple
;; parallel agents. The state should contain:
;;
;;  - previoius-response-id
;;  - next-eval-id
;;  - agent-environment
;;
;; We also need a message passing between agents. Or actually, we can
;; have separate Scheme instance per agent so the state can be
;; global. We still need:
;;
;;  - message passing between agents
;;  - cron for timed polling
;;  - etc?

;; Stores the ID of the previous LLM response. The previsious response
;; ID is used to chain the requests i.e. building the conversation
;; context.
(define previous-response-id "")

;; The next `scheme_eval' tool call ID.
(define next-eval-id 0)

;; Defines the agent's global environment.
(define agent-environment (interaction-environment))

;; Agent loop calls LLM API with inputs, processes the LLM outputs,
;; and makes subsequent calls as long as LLM asks the agent to make
;; function calls. The function returns the final LLM message. The
;; inputs can be on of the following forms:
;;
;;  - user messages:
;;
;;   (message <prompt>...)
;;
;;  - tool results:
;;
;;   (tool-result (<call-id> . <call-result>)...)
(define (agent-loop inputs)
  (newline)
  (agent::loop inputs previous-response-id))

;; Implements the Apply Scheme agent loop. The inputs specify the LLM
;; call as specified for agent-loop. The response-id specifies the
;; previous response ID that should be used in the LLM requests.
(define (agent::loop inputs response-id)
  (let* ((resp (llm-call inputs response-id))
         (tool-outputs '())
         (usage #f)
         (messages ""))

    ;; (display "resp: ") (display resp) (newline)

    ;; The response is a list of assoc-pairs. The assoc pair is one of
    ;; the following forms:
    ;;
    ;;  - Response ID:
    ;;
    ;;    (id . "<response-id>")
    ;;
    ;;  - Response message:
    ;;
    ;;    (message . "<message-type>" . "<message-text>"))
    ;;
    ;; - Function call:
    ;;
    ;;   (function-call "<function-name>" "<call-id>" <function-arguments>))
    ;;
    ;;   where <function-arguments> is the argument JSON object as
    ;;   association list.
    ;;
    ;; - API token usage:
    ;;
    ;;   (usage (input-tokens     . <count>)
    ;;          (output-tokens    . <count>)
    ;;          (total-tokens     . <count>)
    ;;          (cached-tokens    . <count>)
    ;;          (reasoning-tokens . <count>))

    (for-each (lambda (item)
                (cond
                 ((symbol=? (car item) 'id)
                  (set! response-id (cdr item)))

                 ((symbol=? (car item) 'message)
                  (case (cadr item)
                    (("output_text")
                     (let ((txt (cddr item)))
                       (if (string? txt)
                           (set! messages (string-append messages txt)))))
                    (else
                     (display "unknown message type: ") (display (cadr item))
                     (newline))))

                 ((symbol=? (car item) 'function-call)
                  (let ((call-id     (caddr item))
                        (call-result (agent::function-call (cadr item)
                                                           (cdddr item))))
                    (display "  ↳ ") (display call-result) (newline)
                    (set! tool-outputs
                          (cons (cons call-id call-result) tool-outputs))
                    ))

                 ((symbol=? (car item) 'usage)
                  (set! usage (cdr item)))

                 (else
                  (display "unknown output item: ") (display (car item))
                  (newline))))
              resp)

    (if (null? tool-outputs)
        (begin
          ;; Completed assistant turn. Commit converstation state.
          (set! previous-response-id response-id)

          ;; Save agent context size based tokens from the last
          ;; response.
          (if (pair? usage)
              (let ((context-tokens 0)
                    (total-tokens  (assoc 'total-tokens usage))
                    (input-tokens  (assoc 'input-tokens usage))
                    (output-tokens (assoc 'output-tokens usage)))
                (if (pair? total-tokens)
                    (set! context-tokens (cdr total-tokens))
                    (if (and input-tokens output-tokens)
                        (set! context-tokens (+ (cdr input-tokens)
                                                (cdr output-tokens)))))
                (set-context-size! context-tokens)))
          messages)
        (begin
          (agent::loop (cons 'tool-result tool-outputs) response-id)
          ))))

(define (agent::function-call name arguments)
  (case name
    (("scheme_eval")
     (agent::scheme-eval arguments))
    (else
     (display "unknown function: ") (display name) (newline)
     (string-append "error: unknown function" name))))

(define (agent::scheme-eval arguments)
  (display "  ⚒ λ(") (display arguments) (display ")") (newline)

  ;; Catch and return all errors from the Scheme eval.
  (with-exception-handler
   (lambda (con)
     (let ((err-msg (error-message con))
           (err-loc (error-location con))
           (err-who (error-who con))
           (err-irr (error-irritants con)))
       (display "Agent error:") (newline)
       (display " - message   : ") (display err-msg) (newline)
       (display " - location  : ") (display err-loc) (newline)
       (display " - who       : ") (display err-who) (newline)
       (display " - irritants : ") (display err-irr) (newline)
       (string-append
        "error: " err-msg "\n"
        (if (string? err-loc)
            (string-append "Location: " err-loc "\n")
            "")
        )))
   (lambda ()
     (let ((src (assoc "src" arguments)))
       (if (not src)
           "error: no Scheme source provided"
           (let ((input (open-string-input-port (cdr src)))
                 (result #f))

             (set-port-filename!
              input
              (string-append "eval-" (string-pad (number->string next-eval-id)
                                                 4 #\0)))
             (set! next-eval-id (+ next-eval-id 1))

             (let loop ((form (get-datum input)))
               (unless (eof-object? form)
                 (set! result (eval form agent-environment))
                 (loop (get-datum input))))
             (string-append "result: " (any->string result))
             ))))
   ))

;; Return the agent-loop so the Go harness can save its value.
agent-loop
