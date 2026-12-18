-- An assistant's create_poll makes its open answer the poll, from the
-- work role, where assistants answer (polls.ShowPoll), as show_form puts
-- a form on it: the work role stores the poll, and of an anonymous one
-- only that it is one. The poll's secret comes with the first changeable
-- vote, in the api; the work role reads none of an anonymous poll's
-- tables (00053). Grants take no lock a running release waits on.

-- +goose Up
GRANT INSERT ON chat.polls TO aiyori_work;
GRANT INSERT (message_id) ON chat.anonymous_polls TO aiyori_work;
