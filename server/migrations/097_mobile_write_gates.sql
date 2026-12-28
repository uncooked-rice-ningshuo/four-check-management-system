-- A shared row lock held through commit drains in-flight writes before disabling a type.
CREATE TABLE mobile_write_gates (
    inspection_type_id uuid PRIMARY KEY REFERENCES inspection_types(id) ON DELETE CASCADE,
    enabled boolean NOT NULL DEFAULT false
);
INSERT INTO mobile_write_gates(inspection_type_id) SELECT id FROM inspection_types;
