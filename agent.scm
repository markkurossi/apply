;;
;; Copyright (c) 2026 Markku Rossi
;;
;; All rights reserved.
;;

(import (rnrs lists))

(display "Apply Scheme Agent") (newline)

(define previous-response-id "")

(define (debug-llm-call-msg prompt id)
  '((id . "resp_0106cdf26b9449bd006b293808fec087d2a36968b919591f90") (message "output_text" . "Hello! How can I help you today?")))

(define (debug-llm-call-tool prompt id)
  '((id . "resp_0026b7649a354ed2006b2935b63fd487d280217f8cdf29247c") (function-call "scheme_eval" "call_14fc02e0fa9d4257813ea0348f1613dd" ("src" . "(sqrt 3452345)"))))

;; Agent loop calls LLM API with inputs, processes the LLM outputs,
;; and makes subsequent calls as long as LLM asks the agent to make
;; function calls. The function returns the final LLM message.
;;
;; Inputs are messages:
;;
;;   ('message string...)
;;
;; or tool results:
;;
;;   ('tool-result (<call-id> . <call-result>)...)
(define (agent-loop inputs)
  (newline)
  (agent::loop inputs previous-response-id))

(define (agent::loop inputs response-id)
  (let* ((resp (llm-call inputs response-id))
         (tool-outputs '())
         (messages ""))

    ;; (display "resp: ") (display resp) (newline)

    ;; The response is either message:
    ;;
    ;;   ((id      . "<response-id>")
    ;;    (message . "<message-type>" . "<message-text>"))
    ;;
    ;; or function-call:
    ;;
    ;;   ((id . "<response-id>")
    ;;    (function-call "<function-name>" "<call-id>" <function-arguments>))
    ;;
    ;;   where <function-arguments> is the argument JSON object as
    ;;   association list.

    ;; Process output items (after the (id . "<response-id">) pair).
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
                        (call-result (function-call (cadr item)
                                                    (cdddr item))))
                    (display "  ↳ ") (display call-result) (newline)
                    (set! tool-outputs
                          (cons (cons call-id call-result) tool-outputs))
                    ))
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
          ;; XXX
          messages)
        (begin
          (agent::loop (cons 'tool-result tool-outputs) response-id)
          ))))

(define (function-call name arguments)
  (case name
    (("scheme_eval")
     (scheme-eval arguments))
    (else
     (display "unknown function: ") (display name) (newline)
     (string-append "error: unknown function" name))))

(define (scheme-eval arguments)
  (display "  ⚒ λ(") (display arguments) (display ")") (newline)

  ;; Catch and return all errors from the Scheme eval.
  (with-exception-handler
   (lambda (con)
     (display "Agent error:") (newline)
     (display " - message   : ") (display (error-message con)) (newline)
     (display " - location  : ") (display (error-location con)) (newline)
     (display " - who       : ") (display (error-who con)) (newline)
     (display " - irritants : ") (display (error-irritants con)) (newline)
     (string-append "error: " (error-message con))
     )
   (lambda ()
     (let ((src (assoc "src" arguments)))
       (if (not src)
           "error: no Scheme source provided"
           (let ((env   (interaction-environment))
                 (input (open-string-input-port (cdr src)))
                 (result #f))

             (let loop ((form (get-datum input)))
               (unless (eof-object? form)
                 (set! result (eval form env))
                 (loop (get-datum input))))
             (string-append "result: " (any->string result))
             ))))
   ))

agent-loop
