\restrict dbmate

-- Dumped from database version 19.0 (Debian 19.0-2.pgdg13+1)
-- Dumped by pg_dump version 19.0 (Homebrew)

SET statement_timeout = 0;
SET lock_timeout = 0;
SET idle_in_transaction_session_timeout = 0;
SET transaction_timeout = 0;
SET client_encoding = 'UTF8';
SET standard_conforming_strings = on;
SELECT pg_catalog.set_config('search_path', '', false);
SET check_function_bodies = false;
SET xmloption = content;
SET client_min_messages = warning;
SET row_security = off;

--
-- Name: btree_gin; Type: EXTENSION; Schema: -; Owner: -
--

CREATE EXTENSION IF NOT EXISTS btree_gin WITH SCHEMA public;


--
-- Name: EXTENSION btree_gin; Type: COMMENT; Schema: -; Owner: -
--

COMMENT ON EXTENSION btree_gin IS 'support for indexing common datatypes in GIN';


--
-- Name: pg_trgm; Type: EXTENSION; Schema: -; Owner: -
--

CREATE EXTENSION IF NOT EXISTS pg_trgm WITH SCHEMA public;


--
-- Name: EXTENSION pg_trgm; Type: COMMENT; Schema: -; Owner: -
--

COMMENT ON EXTENSION pg_trgm IS 'text similarity measurement and index searching based on trigrams';


--
-- Name: pgcrypto; Type: EXTENSION; Schema: -; Owner: -
--

CREATE EXTENSION IF NOT EXISTS pgcrypto WITH SCHEMA public;


--
-- Name: EXTENSION pgcrypto; Type: COMMENT; Schema: -; Owner: -
--

COMMENT ON EXTENSION pgcrypto IS 'cryptographic functions';


--
-- Name: vector; Type: EXTENSION; Schema: -; Owner: -
--

CREATE EXTENSION IF NOT EXISTS vector WITH SCHEMA public;


--
-- Name: EXTENSION vector; Type: COMMENT; Schema: -; Owner: -
--

COMMENT ON EXTENSION vector IS 'vector data type and ivfflat and hnsw access methods';


SET default_tablespace = '';

SET default_table_access_method = heap;

--
-- Name: account_tokens; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.account_tokens (
    id uuid DEFAULT uuidv7() NOT NULL,
    account_id uuid NOT NULL,
    token_ciphertext text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: accounts; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.accounts (
    id uuid DEFAULT uuidv7() NOT NULL,
    email text NOT NULL,
    provider text DEFAULT 'gmail'::text NOT NULL,
    provider_account_id text DEFAULT ''::text NOT NULL,
    history_id bigint DEFAULT 0 NOT NULL,
    synced_at timestamp with time zone,
    initial_complete boolean DEFAULT false NOT NULL,
    folder_map jsonb DEFAULT '{}'::jsonb NOT NULL,
    metadata jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT accounts_provider_check CHECK ((provider = ANY (ARRAY['gmail'::text, 'zoho'::text])))
);


--
-- Name: calendar_events; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.calendar_events (
    id uuid DEFAULT uuidv7() NOT NULL,
    account_id uuid NOT NULL,
    provider_event_id text NOT NULL,
    calendar_id text DEFAULT 'primary'::text NOT NULL,
    summary text DEFAULT ''::text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    location text DEFAULT ''::text NOT NULL,
    start_at timestamp with time zone NOT NULL,
    end_at timestamp with time zone NOT NULL,
    all_day boolean DEFAULT false NOT NULL,
    status text DEFAULT 'confirmed'::text NOT NULL,
    html_link text DEFAULT ''::text NOT NULL,
    hangout_link text DEFAULT ''::text NOT NULL,
    attendees jsonb DEFAULT '[]'::jsonb NOT NULL,
    raw_meta jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: contacts; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.contacts (
    id uuid DEFAULT uuidv7() NOT NULL,
    account_id uuid NOT NULL,
    provider_contact_id text NOT NULL,
    name text DEFAULT ''::text NOT NULL,
    email text DEFAULT ''::text NOT NULL,
    phone text DEFAULT ''::text NOT NULL,
    organization text DEFAULT ''::text NOT NULL,
    photo_url text DEFAULT ''::text NOT NULL,
    details jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: mail_labels; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.mail_labels (
    id uuid DEFAULT uuidv7() NOT NULL,
    account_id uuid NOT NULL,
    provider_label_id text NOT NULL,
    name text NOT NULL,
    label_type text DEFAULT 'user'::text NOT NULL,
    messages_total bigint DEFAULT 0 NOT NULL,
    messages_unread bigint DEFAULT 0 NOT NULL,
    threads_unread bigint DEFAULT 0 NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: mail_message_labels; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.mail_message_labels (
    id uuid DEFAULT uuidv7() NOT NULL,
    account_id uuid NOT NULL,
    message_id uuid NOT NULL,
    provider_message_id text NOT NULL,
    provider_label_id text NOT NULL,
    internal_at timestamp with time zone NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: mail_messages; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.mail_messages (
    id uuid DEFAULT uuidv7() NOT NULL,
    account_id uuid NOT NULL,
    thread_id uuid NOT NULL,
    provider_message_id text NOT NULL,
    provider_thread_id text NOT NULL,
    from_addr text DEFAULT ''::text NOT NULL,
    to_addr text DEFAULT ''::text NOT NULL,
    subject text DEFAULT ''::text NOT NULL,
    date_header text DEFAULT ''::text NOT NULL,
    snippet text DEFAULT ''::text NOT NULL,
    internal_at timestamp with time zone NOT NULL,
    label_ids jsonb DEFAULT '[]'::jsonb NOT NULL,
    body jsonb,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: mail_threads; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.mail_threads (
    id uuid DEFAULT uuidv7() NOT NULL,
    account_id uuid NOT NULL,
    provider_thread_id text NOT NULL,
    ai_insights jsonb DEFAULT '{}'::jsonb NOT NULL,
    synced_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: schema_migrations; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.schema_migrations (
    version character varying NOT NULL
);


--
-- Name: account_tokens account_tokens_account_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.account_tokens
    ADD CONSTRAINT account_tokens_account_id_key UNIQUE (account_id);


--
-- Name: account_tokens account_tokens_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.account_tokens
    ADD CONSTRAINT account_tokens_pkey PRIMARY KEY (id);


--
-- Name: accounts accounts_email_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.accounts
    ADD CONSTRAINT accounts_email_key UNIQUE (email);


--
-- Name: accounts accounts_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.accounts
    ADD CONSTRAINT accounts_pkey PRIMARY KEY (id);


--
-- Name: calendar_events calendar_events_account_id_provider_event_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.calendar_events
    ADD CONSTRAINT calendar_events_account_id_provider_event_id_key UNIQUE (account_id, provider_event_id);


--
-- Name: calendar_events calendar_events_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.calendar_events
    ADD CONSTRAINT calendar_events_pkey PRIMARY KEY (id);


--
-- Name: contacts contacts_account_id_provider_contact_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.contacts
    ADD CONSTRAINT contacts_account_id_provider_contact_id_key UNIQUE (account_id, provider_contact_id);


--
-- Name: contacts contacts_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.contacts
    ADD CONSTRAINT contacts_pkey PRIMARY KEY (id);


--
-- Name: mail_labels mail_labels_account_id_provider_label_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.mail_labels
    ADD CONSTRAINT mail_labels_account_id_provider_label_id_key UNIQUE (account_id, provider_label_id);


--
-- Name: mail_labels mail_labels_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.mail_labels
    ADD CONSTRAINT mail_labels_pkey PRIMARY KEY (id);


--
-- Name: mail_message_labels mail_message_labels_account_id_message_id_provider_label_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.mail_message_labels
    ADD CONSTRAINT mail_message_labels_account_id_message_id_provider_label_id_key UNIQUE (account_id, message_id, provider_label_id);


--
-- Name: mail_message_labels mail_message_labels_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.mail_message_labels
    ADD CONSTRAINT mail_message_labels_pkey PRIMARY KEY (id);


--
-- Name: mail_messages mail_messages_account_id_provider_message_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.mail_messages
    ADD CONSTRAINT mail_messages_account_id_provider_message_id_key UNIQUE (account_id, provider_message_id);


--
-- Name: mail_messages mail_messages_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.mail_messages
    ADD CONSTRAINT mail_messages_pkey PRIMARY KEY (id);


--
-- Name: mail_threads mail_threads_account_id_provider_thread_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.mail_threads
    ADD CONSTRAINT mail_threads_account_id_provider_thread_id_key UNIQUE (account_id, provider_thread_id);


--
-- Name: mail_threads mail_threads_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.mail_threads
    ADD CONSTRAINT mail_threads_pkey PRIMARY KEY (id);


--
-- Name: schema_migrations schema_migrations_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.schema_migrations
    ADD CONSTRAINT schema_migrations_pkey PRIMARY KEY (version);


--
-- Name: idx_accounts_provider_account_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_accounts_provider_account_id ON public.accounts USING btree (provider_account_id) WHERE (provider_account_id <> ''::text);


--
-- Name: idx_calendar_events_account_start; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_calendar_events_account_start ON public.calendar_events USING btree (account_id, start_at);


--
-- Name: idx_contacts_account_email; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_contacts_account_email ON public.contacts USING btree (account_id, lower(email));


--
-- Name: idx_contacts_account_name; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_contacts_account_name ON public.contacts USING btree (account_id, name);


--
-- Name: idx_mail_messages_account_date; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_mail_messages_account_date ON public.mail_messages USING btree (account_id, internal_at DESC, provider_message_id DESC);


--
-- Name: idx_mail_messages_labels_gin; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_mail_messages_labels_gin ON public.mail_messages USING gin (label_ids);


--
-- Name: idx_mail_messages_thread; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_mail_messages_thread ON public.mail_messages USING btree (account_id, provider_thread_id, internal_at, provider_message_id);


--
-- Name: idx_mail_messages_thread_fk; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_mail_messages_thread_fk ON public.mail_messages USING btree (thread_id, internal_at);


--
-- Name: idx_mail_msg_labels_lookup; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_mail_msg_labels_lookup ON public.mail_message_labels USING btree (account_id, provider_label_id, internal_at DESC, provider_message_id DESC);


--
-- Name: idx_mail_msg_labels_message; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_mail_msg_labels_message ON public.mail_message_labels USING btree (message_id);


--
-- Name: account_tokens account_tokens_account_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.account_tokens
    ADD CONSTRAINT account_tokens_account_id_fkey FOREIGN KEY (account_id) REFERENCES public.accounts(id) ON DELETE CASCADE;


--
-- Name: calendar_events calendar_events_account_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.calendar_events
    ADD CONSTRAINT calendar_events_account_id_fkey FOREIGN KEY (account_id) REFERENCES public.accounts(id) ON DELETE CASCADE;


--
-- Name: contacts contacts_account_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.contacts
    ADD CONSTRAINT contacts_account_id_fkey FOREIGN KEY (account_id) REFERENCES public.accounts(id) ON DELETE CASCADE;


--
-- Name: mail_labels mail_labels_account_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.mail_labels
    ADD CONSTRAINT mail_labels_account_id_fkey FOREIGN KEY (account_id) REFERENCES public.accounts(id) ON DELETE CASCADE;


--
-- Name: mail_message_labels mail_message_labels_account_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.mail_message_labels
    ADD CONSTRAINT mail_message_labels_account_id_fkey FOREIGN KEY (account_id) REFERENCES public.accounts(id) ON DELETE CASCADE;


--
-- Name: mail_message_labels mail_message_labels_message_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.mail_message_labels
    ADD CONSTRAINT mail_message_labels_message_id_fkey FOREIGN KEY (message_id) REFERENCES public.mail_messages(id) ON DELETE CASCADE;


--
-- Name: mail_messages mail_messages_account_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.mail_messages
    ADD CONSTRAINT mail_messages_account_id_fkey FOREIGN KEY (account_id) REFERENCES public.accounts(id) ON DELETE CASCADE;


--
-- Name: mail_messages mail_messages_thread_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.mail_messages
    ADD CONSTRAINT mail_messages_thread_id_fkey FOREIGN KEY (thread_id) REFERENCES public.mail_threads(id) ON DELETE CASCADE;


--
-- Name: mail_threads mail_threads_account_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.mail_threads
    ADD CONSTRAINT mail_threads_account_id_fkey FOREIGN KEY (account_id) REFERENCES public.accounts(id) ON DELETE CASCADE;


--
-- PostgreSQL database dump complete
--

\unrestrict dbmate


--
-- Dbmate schema migrations
--

INSERT INTO public.schema_migrations (version) VALUES
    ('20261225000001'),
    ('20261225000002'),
    ('20261225000003');
