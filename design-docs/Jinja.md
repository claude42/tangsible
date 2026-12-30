# Jinja

## Situation

tangsible already provides functionality to render templates and show
variables and their values. But sometimes this just isn't enough.

* you want to know the value of a variable when drilling down a host + task
* you just want to make sure the variable is spelled correctly
* you want to evaluate a more complex jinja2 expression and make sure it's
  phrased correctly

## Idea

* Provide a means to quickly enter a jina expression and see its evaluated
  output.
* The whole thing would be context sensitive. I.e. when drilling down into a
  host / task, this would take into account the variables / values of a
  specific host or defined in the context of a specific task.
* In case there's no specific context, then just assume one host (tangsible
  host has the same issue, I think it takes the first host in tha alphabet or
  just the first one it can find...)
* Make this functionality accessible everywhere - via :jinja
  * not sure if that'd be the best name actually
* So the user could just enter ":jinja inventory_hostname" and that would be
  displayed. No {{ }} required (too akward to type...)
* Not sure what'd the best visualization would be
  * Modal dialog
  * or maybe the command just "scrolls up" and the result is displayed below
  * in any case, ESC should make it all disappear
  * y should copy the result to the clipboard

