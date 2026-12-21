;;
;; Copyright (c) 2026 Markku Rossi
;;
;; All rights reserved.
;;

(import (rnrs lists))

(display "Apply Scheme Agent") (newline)

(define previous-response-id "")

(define (debug-llm-call prompt id)
  '((id . "resp_0ebe75b5be497232006b292f952b8487d2905b309ab99021b2") (function-call "scheme_eval" ("src" . "(sqrt 43926)"))))

(define (agent-loop prompt)
  (display "agent-loop") (newline)
  (let* ((resp (debug-llm-call prompt previous-response-id))
         (idp (assoc 'id resp)))
    (if idp
        (set! previous-response-id (cdr idp)))

    (display "resp: ") (display resp) (newline)

    ;; Process output items.
    (for-each (lambda (item)
                (display item) (newline)
                (cond
                 ((symbol=? (car item) 'function-call)
                  (display "function-call")
                  (newline))
                 ((string=? (car item) "function-call")
                  (display "XXX") (newline))
                 (else
                  (display "unknown output item: ") (display (car item))
                  (newline))))
              (cdr resp))
    previous-response-id))

agent-loop
