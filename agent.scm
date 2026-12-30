;;
;; Copyright (c) 2026 Markku Rossi
;;
;; All rights reserved.
;;

(import (rnrs lists)
        (scheme eval)
        (scheme help)
        (filepath walk)
        (srfi 13)                       ; string-pad
        (srfi 28)                       ; format
        (srfi 98)                       ; environment variables
        )

(define verbose #f)

(display "Apply Scheme Agent") (newline)

;; TODO:
;;
;; 1) Create Scheme agent state object so that we can run multiple
;; parallel agents. The state should contain:
;;
;;  - previous-response-id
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
(define agent-environment
  (environment
   '(rnrs base)
   '(rnrs bytevectors)
   '(only (rnrs files) file-exists? file-directory? file-regular?
          file-symbolic-link? current-directory directory-list)
   '(rnrs io ports)
   '(rnrs io simple)
   '(rnrs lists)
   '(rnrs mutable-pairs)
   '(rnrs mutable-strings)
   '(only (rnrs programs) command-line)
   '(rnrs sorting)
   '(rnrs unicode)
   '(srfi 13)
   '(srfi 28)
   '(srfi 98)
   '(only (scheme eval) environment-symbols symbol-info)
   '(scheme help)
   '(filepath walk)
  ))

(define-top-level-value 'current-time current-time agent-environment)
(define-top-level-value 'agent-environment agent-environment agent-environment)

;; Agent loop calls LLM API with inputs, processes the LLM outputs,
;; and makes subsequent calls as long as LLM asks the agent to make
;; function calls. The function returns the final LLM message. The
;; inputs can be on of the following forms:
;;
;;  - user messages:
;;
;;      (message <prompt>...)
;;
;;  - tool results:
;;
;;      (tool-result <call-result>...)
;;
;;    each <call-result> is either a success:
;;
;;      (<call-id> #t "<output-value>")
;;
;;    or a failure:
;;
;;      (<call-id> #f <category> <message> <location>)
;;
;;    where location is:
;;
;;      () or "<source>:<line>[:<column>]"
;;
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
                    (display "  ↳ ")
                    (agent::print-call-result call-result)
                    (newline)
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
     (agent::error (string-append "| unknown function: " name) '())
     )))

(define (agent::scheme-eval arguments)
  (let ((src (assoc "src" arguments)))
    (display "  ⚒ λ ")
    (display (msg-truncate (if src (cdr src) "") 70))
    (newline)

    ;; Catch and return all errors from the Scheme eval.
    (with-exception-handler
     (lambda (con)
       (let ((err-msg (error-message con))
             (err-loc (error-location con))
             (err-who (error-who con))
             (err-irr (error-irritants con)))
         ;; (display "Agent error:") (newline)
         ;; (display " - message   : ") (display err-msg) (newline)
         ;; (display " - location  : ") (display err-loc) (newline)
         ;; (display " - who       : ") (display err-who) (newline)
         ;; (display " - irritants : ") (display err-irr) (newline)
         (agent::error err-msg err-loc)
         ))
     (lambda ()
       (if (not src)
           (agent::error "| no Scheme source provided" '())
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
             (list #t (any->string result))
             ))))
   ))

(define (agent::error msg loc)
  (let ((parts (agent::parse-error msg)))
    (list #f (car parts) (cdr parts) loc)))

(define (agent::parse-error msg)
  (if (or (< (string-length msg) 2)
          (not (char=? (string-ref msg 1) #\space)))
      (cons "error" msg)
      (cons (case (string-ref msg 0)
              ((#\x2260) "syntax error")
              ((#\x22a2) "type error")
              ((#\x22a5) "vm error")
              ((#\|)     "harness error")
              (else      "error"))
            (substring msg 2 (string-length msg)))))

(define (agent::print-call-result call-result)
  (if (car call-result)
      (let ((msg (cadr call-result)))
        ;; #t "<output-value>"
        (display "\x2713; ")
        (if (string? msg)
            (display (msg-truncate msg 70))
            (display call-result))
        )
      (begin
        ;; #f <category> <message> <location>
        (display "\x2717; ")
        (display (cadr call-result)) (display " ")
        (display (caddr call-result))
        )))

(define (msg-truncate msg limit)
  (let ((l (string-length msg)))
    (if (<= l limit)
        msg
        (letrec ((loop (lambda (length suffix-length)
                         (if (< l length)
                             (string-append (substring msg 0
                                                       (- limit suffix-length))
                                            "\x2026;"
                                            (number->string
                                             (- l
                                                (- limit suffix-length)))
                                            "B")
                             (loop (* length 10) (+ suffix-length 1))))))
          ;; Initial suffix: … 9 B
          (loop 10 (+ 1 1 1))))))

;; Return the agent-loop so the Go harness can save its value.
agent-loop
